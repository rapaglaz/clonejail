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

// start.sh writes to it. The home directory of the editor VM has a size limit.
const editorLog = "/home/node/.clonejail.log"

// The first start can download about 700 MB, mostly for the kernel.
const startLimit = 20 * time.Minute

// Tests shorten them.
var (
	probeLimit    = time.Minute
	downloadLimit = 20 * time.Minute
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
	// SIGPIPE means a closed stdout, because withoutSignal keeps stderr out of it. On macOS, Go drops the one of
	// a socket, so a closed browser tab is no signal.
	// SIGQUIT is Ctrl+\ in a terminal. By default Go would end the program at once and leave the VM.
	signal.Notify(signals, os.Interrupt, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGQUIT, syscall.SIGPIPE)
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
		queue := int32(1) // FREAD
		_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), syscall.TIOCFLUSH, uintptr(unsafe.Pointer(&queue)))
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

var (
	errUnregistered = errors.New("the service of Apple container is not registered")
	errNotInstalled = errors.New("Apple container is not installed")
)

const getContainer = "Get it from: https://github.com/apple/container"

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
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%w\n%s", errNotInstalled, getContainer)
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
	tags, err := s.imageTags(ctx)
	return slices.Contains(tags, imageTag()), err
}

func (s session) imageTags(ctx context.Context) ([]string, error) {
	var list strings.Builder
	if err := s.container(ctx, short, &list, "image", "list", "--quiet"); err != nil {
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		}
		return nil, fmt.Errorf("cannot check the image: %w", err)
	}
	return strings.Fields(list.String()), nil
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
	found, err := s.resources(ctx, false)
	if err != nil {
		return err
	}
	args := slices.Concat([]string{"build", "--progress", "plain"}, options, []string{"-t", imageTag(), dir})
	err = s.container(ctx, 15*time.Minute, terminal{s.out}, args...)
	stopped := errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
	if err != nil && ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	// The build starts a stopped builder again. It belongs to the user, and its cache too.
	var cleanup []string
	if builder, existed := found["buildkit"]; !existed {
		cleanup = []string{"stop", "delete"}
	} else if builder.Status.State == "stopped" {
		cleanup = []string{"stop"}
	}
	var left error
	lost, unclear := false, false
	if len(cleanup) == 1 && err != nil {
		// A builder that is still starting is "stopped" in the list too. Then "builder stop" reports success and leaves its VM.
		// After an interruption it is probably starting, so it is removed. After another failure it perhaps never started, and its
		// cache cannot be restored, so the user decides.
		now, unknown := s.resources(context.Background(), false)
		if left = unknown; unknown == nil && now["buildkit"].Status.State != "running" {
			if stopped {
				cleanup, lost = []string{"stop", "delete"}, true
			} else {
				unclear = true
			}
		}
	}
	if len(cleanup) > 0 {
		for _, action := range cleanup {
			left = errors.Join(left, s.container(context.Background(), short, terminal{s.out}, "builder", action))
		}
		if left != nil {
			// Not a result of the build: the tag can already point to the new image.
			s.out.warn("The image builder could not be stopped or removed: %v", left)
		} else if lost {
			s.out.warn("The image builder was removed with its cache, because it was not running yet. The next build creates a new one.")
		} else if unclear {
			s.out.warn("The image builder was not running after the failed build, but its VM may still run. This command removes it with its cache:\n  container builder delete --force")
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

// launch mounts /work, like the other writable places, without setuid programs and device files. The volume keeps
// its files, so a setuid program would still be there in the next VM.
func (s session) launch(ctx context.Context, role string, limit time.Duration, out io.Writer, args ...string) error {
	if err := s.require(ctx, "work"); err != nil {
		return err
	}
	common := []string{"run", "--progress", "none", "--name", s.name(role), "--cap-drop", "ALL", "-m", "4g", "-v", s.name("work") + ":/work:nosuid,nodev"}
	return s.container(ctx, limit, out, slices.Concat(common, s.labels(role), args)...)
}

// downloadOptions: only /work, /tmp, the home directory and /dev/shm are writable, and each has a limit. The root disk has none.
// guard.sh needs the capabilities for the firewall and to become other users.
// loglevel: messages of the kernel would go to a file on the Mac that has no limit.
// max_user_namespaces: guard.sh takes all capabilities from node, but a new namespace would give them back inside it.
var downloadOptions = []string{"--read-only", "--tmpfs", "/tmp:size=1g,nosuid,nodev", "--tmpfs", "/home/node:size=1g,nosuid,nodev", "--kernel-arg", "loglevel=0", "--kernel-arg", "sysctl.user.max_user_namespaces=0",
	"--user", "root", "--cap-add", "CHOWN", "--cap-add", "NET_ADMIN", "--cap-add", "SETUID", "--cap-add", "SETGID", "--cap-add", "SETPCAP"}

func (s session) download(ctx context.Context) error {
	if err := s.container(ctx, short, io.Discard, slices.Concat([]string{"volume", "create", "-s", "20G"}, s.labels("work"), []string{s.name("work")})...); err != nil {
		return err
	}
	fetch := []string{scripts + "fetch.sh"}
	if s.noInstall {
		fetch = append(fetch, "--no-install")
	}
	from := source(s.url)
	if fetch = append(fetch, from.repo); from.ref != "" {
		fetch = append(fetch, from.ref, from.branch)
	}
	started := time.Now()
	err := s.launch(ctx, "fetch", downloadLimit, &vmLog{out: s.out}, slices.Concat(downloadOptions, []string{"--entrypoint", scripts + "guard.sh", imageTag()}, fetch)...)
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
	// Again, because clean --all sees the session only since the lock. Without the image, Apple container could download another one.
	if found, err = s.hasImage(stop.first); err == nil && !found {
		err = errors.New("the image was deleted in the meantime, nothing downloaded\nRun the same command again to build it")
	}
	if err != nil {
		return errors.Join(err, os.Remove(s.file())) // no volume exists yet
	}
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
	// Only /work, /tmp, the home directory and /dev/shm are writable for node, and each has a limit. The root disk has none.
	// It cannot be read-only, because Apple container reaches the sockets only there. So they belong to another user.
	// loglevel: messages of the kernel would go to a file on the Mac that has no limit.
	// workdir: code in the VM can close /work for bridge, and the VM would not start again.
	// max_user_namespaces: as root of a new namespace, node would reach much more code of the VM kernel.
	if err := s.launch(ctx, "vm", 2*time.Minute, io.Discard, "-d", "--init", "--network", "none", "-c", "4", "--user", "bridge", "--workdir", "/",
		"--tmpfs", "/tmp:size=1g,nosuid,nodev", "--tmpfs", "/home/node:size=1g,nosuid,nodev", "--kernel-arg", "loglevel=0", "--kernel-arg", "sysctl.user.max_user_namespaces=0",
		"--publish-socket", dir+"/web.sock:/run/clonejail/web.sock", "--publish-socket", dir+"/app.sock:/run/clonejail/app.sock",
		imageTag(), "node", scripts+"bridge.js", "/run/clonejail/web.sock", "/home/node/.run/editor.sock", "/run/clonejail/app.sock", "127.0.0.1:"+s.port); err != nil {
		return err
	}
	if err := s.require(ctx, "vm"); err != nil {
		return err
	}
	var probe strings.Builder
	if err := s.container(ctx, probeLimit, &vmLog{out: s.out, copy: &probe}, "exec", "--user", "node", s.name("vm"), "node", scripts+"probe.js"); err != nil || !strings.Contains(probe.String(), "ok   no network interface") {
		return errors.Join(errors.New("isolation check failed"), err)
	}
	s.out.done("Isolation checked")
	// Apple container saves the output of the main process on the Mac without a limit, so start.sh writes to a file in the VM.
	// A stopped terminal then holds only the command that shows this file, and not the editor.
	// no-new-privs: Apple container has no option for it. The editor passes it on to its terminals and to all programs in them.
	if err := s.container(ctx, time.Minute, io.Discard, "exec", "-d", "--user", "node", "-e", "CLONEJAIL_TOKEN", s.name("vm"), "setpriv", "--no-new-privs", scripts+"start.sh", "repo"); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	followed := make(chan struct{})
	// The log must be silent before a question appears.
	defer func() { cancel(); <-followed }()
	go func() {
		defer close(followed)
		// The file may not exist yet. A year means no limit, because the log ends with the session.
		// no-new-privs: code in the editor can write to the memory of this process, and without the flag it would avoid its own.
		_ = s.container(ctx, 365*24*time.Hour, &vmLog{out: s.out, token: s.token}, "exec", "--user", "node", s.name("vm"), "setpriv", "--no-new-privs", "sh", "-c", ": >>"+editorLog+"; exec tail -n +1 -f "+editorLog)
		if ctx.Err() == nil {
			s.out.warn("The log of the editor ended, the session continues while the VM runs.")
		}
	}()
	return s.serve(ctx)
}
