package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type session struct {
	owner, token string
	url, port    string
	noInstall    bool   // only for a download, it is not saved
	plain        bool   // a repository of 0.5 whose URL now looks like a pull request
	state        string // directory of the state files
	browser      browser
	in           io.Reader
	out          *screen
	messages     *screen // of the container command itself, on stderr, because scripts read stdout
}

const (
	short = 10 * time.Second
	// for a command that does not stop and for another process that keeps its output open
	outputDelay = time.Second
	// longer than outputDelay, so that only a stopped terminal reaches it
	logLimit = 2 * time.Second
	// the most that a pipe of macOS can hold
	pipeSize = 64 << 10
)

var missing = errors.New("resource missing")

func (s session) container(session context.Context, limit time.Duration, out io.Writer, args ...string) error {
	ctx, cancel := context.WithTimeout(session, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "container", args...)
	// The second Ctrl+C must not interrupt a removal.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = outputDelay
	if slices.Contains(args, "CLONEJAIL_TOKEN") {
		cmd.Env = append(os.Environ(), "CLONEJAIL_TOKEN="+s.token)
	}
	log, _ := out.(*vmLog)
	messages := io.Writer(terminal{s.messages})
	switch out.(type) {
	case *vmLog, terminal:
		messages = out // a VM and a build write to both streams, and a single one keeps the order
	}
	output, err := copyTo(cmd, out, messages)
	if err != nil {
		return err
	}
	err = cmd.Run()
	// The limit is only for the command. Its output can wait longer, because a stopped terminal says nothing about the result.
	return output.wait(session, ctx, errors.Join(err, ctx.Err()), log)
}

// output copies what a command writes. os/exec could do it too, but it gives up one second after the end of the command, also
// when that was successful. Then a stopped terminal looks like a failed download.
type output struct {
	readers, writers []*os.File
	ended            atomic.Bool // the command, not the output
	copied           chan struct{}
}

func copyTo(cmd *exec.Cmd, stdout, stderr io.Writer) (*output, error) {
	o := &output{copied: make(chan struct{})}
	var copies sync.WaitGroup
	pipe := func(to io.Writer) (*os.File, error) {
		r, w, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		o.readers, o.writers = append(o.readers, r), append(o.writers, w)
		copies.Go(func() { o.copy(to, r) })
		return w, nil
	}
	w, err := pipe(stdout)
	cmd.Stdout, cmd.Stderr = w, w
	// A single pipe for the same writer keeps the order of the lines.
	if err == nil && stderr != stdout {
		w, err = pipe(stderr)
		cmd.Stderr = w
	}
	if err != nil {
		closeAll(o.writers)
		return nil, err
	}
	go func() {
		copies.Wait()
		close(o.copied)
	}()
	return o, nil
}

func closeAll(files []*os.File) {
	for _, f := range files {
		f.Close()
	}
}

// copy ends after the command, although another process can still hold the pipe and write to it. What the command itself wrote is
// then in the pipe, so its size is one limit. The other one is the time of waiting for more. The time in which a stopped
// terminal blocks a write does not count, so nothing of the command is lost.
func (o *output) copy(to io.Writer, r *os.File) {
	defer r.Close()
	size, wait := pipeSize, outputDelay
	for buf := make([]byte, 32<<10); size > 0 && wait > 0; {
		ended, started := o.ended.Load(), time.Now()
		if ended {
			r.SetReadDeadline(started.Add(wait))
		}
		n, err := r.Read(buf)
		if ended {
			size -= n
			wait -= time.Since(started)
		}
		if n > 0 {
			to.Write(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

// wait follows the end of the command. After a success the output can wait for a stopped terminal until the session ends. The output
// of a failure has the reason, but a VM can still run, so it waits only until the limit of the command, which ctx has.
func (o *output) wait(session, ctx context.Context, err error, log *vmLog) error {
	o.ended.Store(true)
	closeAll(o.writers)
	for _, r := range o.readers {
		r.SetReadDeadline(time.Now().Add(outputDelay)) // for a read that has already begun
	}
	if log == nil {
		<-o.copied
	} else {
		end := session.Done()
		if err != nil {
			end = ctx.Done()
		}
		select {
		case <-o.copied:
		case <-end:
		}
		select {
		case <-o.copied:
			log.close()
		case <-time.After(logLimit):
			log.silent.Store(true)
		}
	}
	if err == nil {
		err = session.Err()
	}
	return err
}

func (s session) name(role string) string { return "clonejail-" + s.owner + "-" + role }

func (s session) labels(role string) []string {
	labels := []string{"--label", "clonejail.owner=" + s.owner, "--label", "clonejail.role=" + role}
	if role == "work" {
		labels = append(labels, "--label", "clonejail.name="+s.title(), "--label", "clonejail.url="+s.url, "--label", "clonejail.port="+s.port)
	}
	return labels
}

type resource struct {
	ID            string
	Configuration struct {
		Labels map[string]string
		Image  struct { // only containers have one, like the status
			Reference  string
			Descriptor struct{ Digest string }
		}
	}
	Status struct{ State string }
}

func (s session) owns(r resource, role string) bool {
	labels := r.Configuration.Labels
	return labels["clonejail.owner"] == s.owner && labels["clonejail.role"] == role
}

// resources returns all containers or all volumes by name. An error means unknown, never "nothing there".
func (s session) resources(ctx context.Context, volumes bool) (map[string]resource, error) {
	args := []string{"list", "--all", "--format", "json"}
	if volumes {
		args = []string{"volume", "list", "--format", "json"}
	}
	var buf strings.Builder
	if err := s.container(ctx, short, &buf, args...); err != nil {
		return nil, fmt.Errorf("cannot list resources: %w", err)
	}
	var rows []resource
	if json.Unmarshal([]byte(buf.String()), &rows) != nil || rows == nil {
		return nil, errors.New("invalid resource list")
	}
	found := map[string]resource{}
	for _, r := range rows {
		if _, seen := found[r.ID]; r.ID == "" || seen || r.Configuration.Labels == nil {
			return nil, errors.New("incomplete resource list")
		}
		found[r.ID] = r
	}
	return found, nil
}

func (s session) find(ctx context.Context, role string) (resource, error) {
	found, err := s.resources(ctx, role == "work")
	if err != nil {
		return resource{}, err
	}
	r, ok := found[s.name(role)]
	if !ok {
		return r, missing
	}
	if !s.owns(r, role) {
		return r, fmt.Errorf("unexpected labels of %s", r.ID)
	}
	return r, nil
}

func (s session) require(ctx context.Context, role string) error {
	_, err := s.find(ctx, role)
	return err
}

func (s session) remove(ctx context.Context, role string) error {
	// A new list confirms removal, even when delete failed.
	err := s.require(ctx, role)
	if err == nil {
		args := []string{"volume", "delete", s.name(role)}
		if role != "work" {
			// Without an orderly stop the last writes to the volume can be lost. Its failure must not keep the VM.
			_ = s.container(ctx, short, io.Discard, "stop", "-t", "2", s.name(role))
			args = []string{"delete", "--force", s.name(role)}
		}
		reason := s.container(ctx, short, io.Discard, args...)
		for attempt := 0; attempt < 10 && err == nil; attempt++ {
			time.Sleep(100 * time.Millisecond)
			err = s.require(ctx, role)
		}
		if err == nil {
			return errors.Join(fmt.Errorf("%s still exists", s.name(role)), reason)
		}
	}
	if err == missing {
		return nil
	}
	return err
}

// quietly shows the messages of the container commands after the removal, because a stopped terminal would block it.
func (s session) quietly(removal func(session) error) error {
	var messages bytes.Buffer
	quiet := s
	quiet.messages = newScreen(&messages)
	err := removal(quiet)
	if messages.Len() > 0 {
		// An error here must not make the removal look failed.
		_, _ = s.messages.Write(messages.Bytes())
	}
	return err
}

// removeVMs keeps the volume. It has its own deadline because the context of the session is already cancelled.
func (s session) removeVMs() error { return s.quietly(session.removeVMsNow) }

func (s session) removeVMsNow() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := errors.Join(s.remove(ctx, "vm"), s.remove(ctx, "fetch")); err != nil {
		return fmt.Errorf("VM may still be running: %w\nThe code was not deleted. Try: clonejail clean\nTo remove everything by hand, check ownership first, then in this order:\n%s", err, s.manual("vm", "fetch", "work"))
	}
	return os.RemoveAll(s.sockets())
}

// deleteAll needs the lock. The state file goes last, when lists confirmed that nothing else is left.
func (s session) deleteAll() error { return s.quietly(session.deleteAllNow) }

func (s session) deleteAllNow() error {
	if err := s.removeVMsNow(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := s.remove(ctx, "work"); err != nil {
		return fmt.Errorf("%w\nCheck ownership before removal:\n%s", err, s.manual("work"))
	}
	return os.Remove(s.file())
}

func (s session) manual(roles ...string) string {
	var lines []string
	for _, role := range roles {
		command := "container delete --force "
		if role == "work" {
			command = "container volume delete "
		}
		lines = append(lines, command+s.name(role))
	}
	return strings.Join(lines, "\n")
}
