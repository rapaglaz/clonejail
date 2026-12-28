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
	"syscall"
	"time"
)

type session struct {
	owner, token string
	url, port    string
	noInstall    bool   // only for a download, it is not saved
	state        string // directory of the state files
	browser      browser
	in           io.Reader
	out          *screen
}

const (
	short = 10 * time.Second
	// for a command that does not stop and for a pipe that stays open
	outputDelay = time.Second
	// longer than outputDelay, so that only a stopped terminal reaches it
	logLimit = 2 * time.Second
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
	messages := io.Writer(terminal{s.out})
	if log != nil {
		messages = log // the VM writes to both streams
	}
	output, err := copyTo(cmd, out, messages)
	if err != nil {
		return err
	}
	// The limit is only for the command. Its output can wait longer, because a stopped terminal says nothing about the result.
	err = errors.Join(cmd.Run(), ctx.Err())
	return output.wait(session, err, log)
}

// output is what a command wrote and the terminal has not shown yet. os/exec could copy it too, but it gives up one second
// after the end of the command, also when that was successful. Then a stopped terminal looks like a failed download.
type output struct {
	readers, writers []*os.File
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
		copies.Go(func() { io.Copy(to, r) })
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
		closeAll(o.readers)
		return nil, err
	}
	go func() {
		copies.Wait()
		closeAll(o.readers)
		close(o.copied)
	}()
	return o, nil
}

func closeAll(files []*os.File) {
	for _, f := range files {
		f.Close()
	}
}

// wait follows the end of the command. After a success the whole output is worth waiting for, until the session ends. After a failure
// or an interruption the removal of the VM is more important, for example when the terminal is stopped with Ctrl+S.
func (o *output) wait(session context.Context, err error, log *vmLog) error {
	closeAll(o.writers)
	if err == nil {
		select {
		case <-o.copied:
		case <-session.Done():
			err = session.Err()
		}
	}
	if err != nil {
		// Another process can still hold the pipe.
		defer time.AfterFunc(outputDelay, func() { closeAll(o.readers) }).Stop()
		if log == nil {
			<-o.copied
			return err
		}
		select {
		case <-o.copied:
		case <-time.After(logLimit):
			log.silent.Store(true)
			return err
		}
	}
	if log != nil {
		log.close()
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
	Configuration struct{ Labels map[string]string }
	Status        struct{ State string } // only containers have one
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
	quiet.out = newScreen(&messages)
	err := removal(quiet)
	if messages.Len() > 0 {
		// An error here must not make the removal look failed.
		_, _ = s.out.Write(messages.Bytes())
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
