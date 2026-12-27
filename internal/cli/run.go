package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/rapaglaz/clonejail/image"
)

const scripts = "/opt/clonejail/"

// The first start can download about 700 MB, mostly for the kernel.
const startLimit = 20 * time.Minute

// Tests shorten them.
var (
	probeLimit    = time.Minute
	downloadLimit = 20 * time.Minute
	// Longer than the time until macOS repeats a key that is held down
	enterPause = 2 * time.Second
)

func imageTag() string {
	h := sha256.New()
	files, _ := image.Files.ReadDir(".")
	for _, file := range files {
		data, _ := image.Files.ReadFile(file.Name())
		fmt.Fprintf(h, "%s\x00%s\x00", file.Name(), data)
	}
	return fmt.Sprintf("clonejail:%x", h.Sum(nil)[:6])
}

type signalled struct{ os.Signal }

func (s signalled) Error() string { return "stopped by signal: " + s.String() }

// stops tells the first signal from the second one: the first ends the session, the second answers the question with no.
type stops struct{ first, second context.Context }

func watchSignals() (stops, func()) {
	signals := make(chan os.Signal, 4)
	// SIGPIPE means a closed stdout or stderr. On macOS, Go drops the one of a socket, so a closed browser tab is no signal.
	signal.Notify(signals, os.Interrupt, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGPIPE)
	first, stopFirst := context.WithCancelCause(context.Background())
	second, stopSecond := context.WithCancel(context.Background())
	go func() {
		stopFirst(signalled{<-signals})
		<-signals
		stopSecond()
	}()
	return stops{first, second}, func() { signal.Stop(signals) }
}

func (s stops) byCtrlC() bool { return context.Cause(s.first) == signalled{os.Interrupt} }

func (s session) interactive() bool { return isTerminal(s.in) && s.out.tty }

const answerLimit = 100

// ask returns false when there is no answer: on a signal, at the end of the input, when the question could not be
// shown and when the line is too long. Enter is an empty answer.
func (s session) ask(ctx context.Context, question string) (string, bool) {
	if file, ok := s.in.(*os.File); ok && isTerminal(file) {
		// Keys pressed before the question are not an answer to it.
		discardKeys(file.Fd())
	}
	if _, err := fmt.Fprint(s.out, s.out.paint(bold, question)); err != nil {
		return "", false
	}
	answer := make(chan string, 1)
	ended := make(chan struct{})
	go func() {
		var line []byte
		for buf := make([]byte, 1); ; {
			if n, err := s.in.Read(buf); err != nil || n == 0 {
				close(ended)
				return
			}
			if buf[0] == '\n' {
				break
			}
			if len(line) <= answerLimit {
				line = append(line, buf[0])
			}
		}
		if len(line) > answerLimit {
			// The part that does not fit could change the meaning. It is read, so that the shell does not get it.
			close(ended)
			return
		}
		answer <- strings.TrimSpace(string(line))
	}()
	select {
	case text := <-answer:
		return text, true
	case <-ended:
	case <-ctx.Done():
	}
	fmt.Fprintln(s.out)
	return "", false
}

func discardKeys(tty uintptr) {
	queue := int32(1) // FREAD
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, tty, syscall.TIOCFLUSH, uintptr(unsafe.Pointer(&queue)))
}

// onEnter calls action for an empty line, until stop returns. stop cancels the context of the action. A read that waits
// could not be ended, so it would take the answer to the next question. The terminal is opened again for this, because the
// shell shares the mode of the standard input.
func (s session) onEnter(ctx context.Context, action func(context.Context)) (stop func()) {
	if !s.interactive() {
		return func() {}
	}
	tty, err := syscall.Open("/dev/tty", syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		s.out.warn("Enter does not work in this session: %v", err)
		return func() {}
	}
	// In the background, macOS stops a process that reads or discards keys, and the ports would stop with it.
	foreground := func() bool {
		var group int32
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(tty), syscall.TIOCGPGRP, uintptr(unsafe.Pointer(&group)))
		return errno == 0 && int(group) == syscall.Getpgrp()
	}
	ctx, cancel := context.WithCancel(ctx)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		defer syscall.Close(tty)
		last := time.Now() // an Enter from before the editor was ready does not count either
		for line := make([]byte, 1024); ; {
			select {
			case <-ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
			if !foreground() {
				continue
			}
			// The terminal gives one whole line, or an error when there is none.
			n, err := syscall.Read(tty, line)
			if err != nil {
				continue
			}
			if string(line[:n]) == "\n" && time.Since(last) >= enterPause {
				action(ctx)
			}
			// Pasted lines and a key that is held down are one request, so each line starts the pause again.
			if foreground() {
				discardKeys(uintptr(tty))
			}
			last = time.Now()
		}
	}()
	return func() { cancel(); <-ended }
}

var errUnregistered = errors.New("the service of Apple container is not registered")

// available only checks. It returns errUnregistered only when Apple container itself says so, never for an unclear answer.
func (s session) available(ctx context.Context) error {
	var out strings.Builder
	err := s.container(ctx, short, &out, "system", "status", "--format", "json")
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	var exit *exec.ExitError
	var answer struct{ Status string }
	// A command that was stopped at its limit has the code -1.
	if errors.As(err, &exit) && exit.ExitCode() == 1 && json.Unmarshal([]byte(out.String()), &answer) == nil && answer.Status == "unregistered" {
		err = errUnregistered
	}
	return fmt.Errorf("%w\nStart the service with: container system start", err)
}

// ensureService never stops the service again, because "system stop" also stops the containers of other programs.
func (s session) ensureService(ctx context.Context) error {
	err := s.available(ctx)
	if !errors.Is(err, errUnregistered) {
		return err
	}
	fmt.Fprintln(s.out, "Starting Apple container. The first start can take several minutes, because it downloads a Linux kernel.")
	// Without the option it asks about a missing kernel, but it gets no input. An existing kernel is kept.
	if err := s.container(ctx, startLimit, io.Discard, "system", "start", "--enable-kernel-install"); err != nil {
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		}
		return fmt.Errorf("Apple container was not started completely: %w\nComplete it with: container system start", err)
	}
	return s.available(ctx)
}

// hasImage reads a list, because "image inspect" gives the same status for a missing image and for other errors.
func (s session) hasImage(ctx context.Context) (bool, error) {
	var list strings.Builder
	if err := s.container(ctx, short, &list, "image", "list", "--quiet"); err != nil {
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		}
		return false, fmt.Errorf("cannot check the image: %w", err)
	}
	return slices.Contains(strings.Fields(list.String()), imageTag()), nil
}

const licenseNotice = `
┌─ LICENSE ─────────────────────────────────────────────┐
│ The image contains VS Code Server from Microsoft.     │
│ Read the license before you accept it:                │
│ https://code.visualstudio.com/license/server          │
└───────────────────────────────────────────────────────┘
`

// license treats Enter as yes. This is safe only because ask discards keys pressed earlier and a real person has to
// be there: without a terminal the answer is always no.
func (s session) license(ctx context.Context) error {
	refused := errors.New("license not accepted, nothing downloaded")
	if !s.interactive() {
		return fmt.Errorf("%w\nThe question about the license of VS Code Server needs a terminal", refused)
	}
	if _, err := fmt.Fprint(s.out, s.out.paint(yellow, licenseNotice)); err != nil {
		return refused
	}
	answer, ok := s.ask(ctx, "Accept the license and build the image? [Y/n] ")
	if !ok || !slices.Contains([]string{"", "y", "yes"}, strings.ToLower(answer)) {
		return refused
	}
	return nil
}

// build needs the accepted license.
func (s session) build(ctx context.Context, options ...string) error {
	dir, err := os.MkdirTemp("", "clonejail-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err = os.CopyFS(dir, image.Files); err != nil {
		return err
	}
	var list strings.Builder
	if err = s.container(ctx, short, &list, "list", "--quiet"); err != nil {
		return err
	}
	args := slices.Concat([]string{"build", "--progress", "plain"}, options, []string{"-t", imageTag(), dir})
	err = s.container(ctx, 15*time.Minute, terminal{s.out}, args...)
	if !slices.Contains(strings.Fields(list.String()), "buildkit") {
		var left error
		for _, action := range []string{"stop", "delete"} {
			left = errors.Join(left, s.container(context.Background(), short, terminal{s.out}, "builder", action))
		}
		if left != nil {
			// Not a result of the build: the tag can already point to the new image.
			s.out.warn("The image builder could not be removed: %v", left)
		}
	}
	return err
}

// update keeps the tag, so the current image stays in use until the new one is complete.
func (s session) update(ctx context.Context) error {
	if err := s.ensureService(ctx); err != nil {
		return err
	}
	err := s.license(ctx)
	if err == nil {
		err = s.build(ctx, "--no-cache", "--pull")
	}
	if err != nil {
		return fmt.Errorf("the image was not updated: %w", err)
	}
	s.out.result("Image updated. Saved sessions use it from the next open.")
	return nil
}

func (s session) launch(ctx context.Context, role string, limit time.Duration, out io.Writer, args ...string) error {
	if err := s.require(ctx, "work"); err != nil {
		return err
	}
	common := []string{"run", "--progress", "none", "--name", s.name(role), "--cap-drop", "ALL", "-m", "4g", "-v", s.name("work") + ":/work"}
	return s.container(ctx, limit, out, slices.Concat(common, s.labels(role), args)...)
}

func (s session) download(ctx context.Context) error {
	if err := s.container(ctx, short, io.Discard, slices.Concat([]string{"volume", "create", "-s", "20G"}, s.labels("work"), []string{s.name("work")})...); err != nil {
		return err
	}
	fetch := []string{scripts + "fetch.sh"}
	if s.noInstall {
		fetch = append(fetch, "--no-install")
	}
	repo, number := source(s.url)
	if fetch = append(fetch, repo); number != "" {
		fetch = append(fetch, number)
	}
	started := time.Now()
	err := s.launch(ctx, "fetch", downloadLimit, &vmLog{out: s.out}, append([]string{"--user", "root", "--cap-add", "CHOWN", "--cap-add", "NET_ADMIN", "--cap-add", "SETUID", "--cap-add", "SETGID", "--cap-add", "SETPCAP",
		"--entrypoint", scripts + "guard.sh", imageTag()}, fetch...)...)
	// The error alone is not enough, because the list of volumes before the download has a limit of its own.
	if errors.Is(err, context.DeadlineExceeded) && time.Since(started) >= downloadLimit && !s.noInstall {
		return fmt.Errorf("%w\nIf the installation of the dependencies takes too long, skip it with: --no-install", err)
	}
	if err != nil {
		return err
	}
	return s.remove(ctx, "fetch")
}

// start downloads the code of a new session. Until the state file says ready, a failure deletes everything.
func (s session) start(stop stops) error {
	if err := s.ensureService(stop.first); err != nil {
		return err
	}
	found, err := s.hasImage(stop.first)
	if err != nil {
		return err
	}
	if !found {
		if err := s.license(stop.first); err != nil {
			return err
		}
		if err := s.build(stop.first); err != nil {
			return err
		}
	}
	f, err := s.create()
	if err != nil {
		return err
	}
	defer f.Close()
	fmt.Fprintln(s.out, s.out.paint(bold, fmt.Sprintf("Session %s, VM %s", s.title(), s.name("vm"))))
	if err := s.download(stop.first); err != nil {
		if stop.first.Err() != nil {
			err = context.Cause(stop.first)
		}
		return errors.Join(fmt.Errorf("download not finished: %w", err), s.deleteAll())
	}
	if err := mark(f, ready); err != nil {
		if readMark(f) != ready {
			return fmt.Errorf("cannot save the state of %s, so it cannot be opened: %w\nCheck the free space of the disk, remove the session with: clonejail clean\nThen download the repository again", s.title(), err)
		}
		return fmt.Errorf("cannot save the state of %s, not opened, the code is kept: %w\nTry: clonejail open %s", s.title(), err, s.title())
	}
	s.out.done("Code downloaded")
	return s.edit(stop)
}

// edit runs the VM without a network. From here only the answer "y" deletes the code.
func (s session) edit(stop stops) error {
	err := s.runVM(stop.first)
	if err != nil && stop.first.Err() != nil {
		err = context.Cause(stop.first)
	}
	failed := s.removeVMs()
	if stop.byCtrlC() && s.interactive() {
		// The terminal writes ^C without the end of the line, also for a second one during the removal.
		fmt.Fprintln(s.out)
	}
	if failed != nil {
		return errors.Join(err, failed)
	}
	s.out.result("VM deleted")
	if stop.byCtrlC() && stop.second.Err() == nil && s.interactive() {
		if answer, _ := s.ask(stop.second, "Delete the code too? [y/N] "); answer == "y" {
			if failed := s.deleteAll(); failed != nil {
				return errors.Join(err, failed)
			}
			s.out.result("Code deleted")
			return err
		}
	}
	s.out.result("Code saved. Open it again with: %s", s.out.paint(cyan, "clonejail open "+s.title()))
	return err
}

func (s session) runVM(ctx context.Context) error {
	dir := s.sockets()
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	if err := s.launch(ctx, "vm", 2*time.Minute, io.Discard, "-d", "--init", "--network", "none", "-c", "4", "-e", "CLONEJAIL_TOKEN",
		"--publish-socket", dir+"/web.sock:/run/clonejail/web.sock", "--publish-socket", dir+"/app.sock:/run/clonejail/app.sock",
		imageTag(), scripts+"start.sh", "repo", s.port); err != nil {
		return err
	}
	if err := s.require(ctx, "vm"); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	followed := make(chan struct{})
	// The log must be silent before a question appears.
	defer func() { cancel(); <-followed }()
	go func() {
		defer close(followed)
		_ = s.container(ctx, 24*time.Hour, &vmLog{out: s.out, token: s.token}, "logs", "--follow", s.name("vm"))
		if ctx.Err() == nil {
			s.out.warn("The log of the VM ended, the session continues.")
		}
	}()
	var probe strings.Builder
	if err := s.container(ctx, probeLimit, &vmLog{out: s.out, copy: &probe}, "exec", s.name("vm"), "node", scripts+"probe.js"); err != nil || !strings.Contains(probe.String(), "ok   no network interface") {
		return errors.Join(errors.New("isolation check failed"), err)
	}
	s.out.done("Isolation checked")
	return s.serve(ctx)
}
