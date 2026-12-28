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

const short = 10 * time.Second

var missing = errors.New("resource missing")

func (s session) container(ctx context.Context, limit time.Duration, out io.Writer, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "container", args...)
	// The second Ctrl+C must not interrupt a removal.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = time.Second
	if slices.Contains(args, "CLONEJAIL_TOKEN") {
		cmd.Env = append(os.Environ(), "CLONEJAIL_TOKEN="+s.token)
	}
	cmd.Stdout, cmd.Stderr = out, terminal{s.out}
	if log, ok := out.(*vmLog); ok {
		// The VM writes to both streams.
		cmd.Stderr = log
		defer log.close()
	}
	return errors.Join(cmd.Run(), ctx.Err())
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

// removeVMs keeps the volume. It has its own deadline because the context of the session is already cancelled.
func (s session) removeVMs() error {
	// A stopped terminal must not keep the VM, so the messages of the commands wait until the removal is over.
	var messages bytes.Buffer
	out := s.out
	s.out = newScreen(&messages)
	defer func() { messages.WriteTo(out) }()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := errors.Join(s.remove(ctx, "vm"), s.remove(ctx, "fetch")); err != nil {
		return fmt.Errorf("VM may still be running: %w\nThe code was not deleted. Try: clonejail clean\nTo remove everything by hand, check ownership first, then in this order:\n%s", err, s.manual("vm", "fetch", "work"))
	}
	return os.RemoveAll(s.sockets())
}

// deleteAll needs the lock. The state file goes last, when lists confirmed that nothing else is left.
func (s session) deleteAll() error {
	if err := s.removeVMs(); err != nil {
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
