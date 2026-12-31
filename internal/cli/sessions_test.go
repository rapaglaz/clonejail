package cli

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func (f fixture) stateDir() string { return f.dir + "/home/.local/state/clonejail/sessions" }

// states returns the contents of all state files.
func (f fixture) states() string {
	var all string
	files, _ := filepath.Glob(f.stateDir() + "/*")
	for _, file := range files {
		all += read(file)
	}
	return all
}

// seed creates a session as an earlier run left it. The content "-" means no state file.
func (f fixture) seed(t *testing.T, url, content string, roles ...string) session {
	t.Helper()
	s := session{owner: strings.ToLower(rand.Text()), url: url, port: "4300", state: f.stateDir()}
	if err := os.MkdirAll(s.state, 0o700); err != nil {
		t.Fatal(err)
	}
	if content != "-" {
		write(s.file(), content)
	}
	for _, role := range roles {
		f.put(s, role, nil)
	}
	return s
}

func (f fixture) put(s session, role string, change map[string]string) {
	labels := map[string]string{}
	for i, arg := range s.labels(role) {
		if i%2 == 1 {
			key, value, _ := strings.Cut(arg, "=")
			labels[key] = value
		}
	}
	for key, value := range change {
		labels[key] = value
	}
	text, _ := json.Marshal(labels)
	write(filepath.Join(f.dir, fakePath(s.name(role))), string(text))
}

func (f fixture) has(s session, role string) bool {
	return read(filepath.Join(f.dir, fakePath(s.name(role)))) != ""
}

func (f fixture) status(t *testing.T, s session, want string) {
	t.Helper()
	status, out, msg := run("list")
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && (fields[0] == s.title() || fields[0] == "clonejail-"+s.owner) {
			if fields[1] != want {
				t.Errorf("state %s, want %s", fields[1], want)
			}
			return
		}
	}
	t.Errorf("session not listed: %d %s %s", status, out, msg)
}

// console is a program in a real pseudo-terminal, because without one no answer counts.
type console struct {
	cmd    *exec.Cmd
	master *os.File
	mu     sync.Mutex
	text   strings.Builder
	closed chan struct{}
}

func openTerminal(t *testing.T) (master, tty *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	name := make([]byte, 128)
	for _, call := range []struct{ request, arg uintptr }{{syscall.TIOCPTYGRANT, 0}, {syscall.TIOCPTYUNLK, 0}, {syscall.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))}} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), call.request, call.arg); errno != 0 {
			t.Fatal(errno)
		}
	}
	path, _, _ := strings.Cut(string(name), "\x00")
	tty, err = os.OpenFile(path, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	return master, tty
}

func (f fixture) console(t *testing.T, args ...string) *console {
	t.Helper()
	master, tty := openTerminal(t)
	defer tty.Close()
	exe, _ := os.Executable()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	c := &console{cmd: exec.CommandContext(ctx, exe, args...), master: master, closed: make(chan struct{})}
	c.cmd.Env = append(os.Environ(), "CJ_CHILD=1")
	c.cmd.Stdin, c.cmd.Stdout, c.cmd.Stderr = tty, tty, tty
	c.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(c.closed)
		for buf := make([]byte, 4096); ; {
			n, err := master.Read(buf)
			c.mu.Lock()
			c.text.Write(buf[:n])
			c.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		if c.cmd.ProcessState == nil {
			c.cmd.Wait()
		}
		master.Close()
	})
	return c
}

func (c *console) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text.String()
}

func (c *console) expect(t *testing.T, text string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if strings.Contains(c.String(), text) {
			return
		}
	}
	t.Fatalf("no %q in\n%s", text, c)
}

func (c *console) press(t *testing.T, keys string) {
	t.Helper()
	if _, err := c.master.WriteString(keys); err != nil {
		t.Fatal(err)
	}
}

// onlyCtrlQ is "stty -ixany noflsh". By default each key continues a stopped terminal of macOS, and Ctrl+C does it even without ixany.
func (c *console) onlyCtrlQ(t *testing.T) {
	t.Helper()
	var settings syscall.Termios
	for _, request := range []uintptr{syscall.TIOCGETA, syscall.TIOCSETA} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, c.master.Fd(), request, uintptr(unsafe.Pointer(&settings))); errno != 0 {
			t.Fatal(errno)
		}
		settings.Iflag &^= syscall.IXANY
		settings.Lflag |= syscall.NOFLSH
	}
}

func (c *console) end(t *testing.T) int {
	t.Helper()
	c.cmd.Wait()
	select {
	case <-c.closed:
	case <-time.After(300 * time.Millisecond): // a killed session can leave the terminal open
	}
	return c.cmd.ProcessState.ExitCode()
}

func (f fixture) answer(t *testing.T, keys string, args ...string) (int, string) {
	t.Helper()
	c := f.console(t, args...)
	c.expect(t, "[y/N] ")
	c.press(t, keys)
	return c.end(t), c.String()
}

// working starts a session in a terminal and waits until the browser opens.
func (f fixture) working(t *testing.T, args ...string) *console {
	t.Helper()
	f.forget("socket", "opened", "token")
	c := f.console(t, args...)
	f.editor(t)
	f.wait(t, "opened")
	return c
}

func (f fixture) current(url string) session {
	return session{owner: f.get("owner"), url: url, state: f.stateDir()}
}

func TestCtrlC(t *testing.T) {
	const ctrlC = "\x03"
	for _, test := range []struct {
		name, keys string
		signal     syscall.Signal
		deleted    bool
	}{
		{name: "y", keys: "y\n", deleted: true},
		{name: "Enter", keys: "\n"},
		{name: "n", keys: "n\n"},
		{name: "yes", keys: "yes\n"},
		{name: "end of input", keys: "\x04"},
		{name: "second Ctrl+C", keys: ctrlC},
		{name: "SIGTERM", signal: syscall.SIGTERM},
		{name: "SIGHUP", signal: syscall.SIGHUP},
		{name: "SIGQUIT", signal: syscall.SIGQUIT},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := setup(t, "")
			c := f.working(t, sample, "--port", freePort(t))
			s := f.current(sample)
			if test.signal != 0 {
				c.cmd.Process.Signal(test.signal)
			} else {
				c.press(t, ctrlC)
				c.expect(t, "Delete the code too? [y/N] ")
				if f.has(s, "vm") {
					t.Error("asked before the VM was removed")
				}
				c.press(t, test.keys)
			}
			if status := c.end(t); status != 0 {
				t.Fatal(status, c)
			}
			if test.signal != 0 && strings.Contains(c.String(), "[y/N]") {
				t.Error("asked after", test.name)
			}
			if test.deleted {
				f.left(t)
				if f.states() != "" {
					t.Error("state file remains")
				}
				return
			}
			f.left(t, "work")
			f.status(t, s, saved)
		})
	}
}

// Keys pressed while the VM is being removed are not an answer.
func TestEarlyAnswer(t *testing.T) {
	f := setup(t, "hang-probe")
	c := f.console(t, sample, "--port", freePort(t))
	f.wait(t, "waiting")
	c.press(t, "\x03")
	f.wait(t, "removing")
	c.press(t, "y\ny")
	c.expect(t, "[y/N] ")
	c.press(t, "\n")
	c.end(t)
	f.left(t, "work")
}

// The log of the VM blocks in a stopped terminal, and so would the messages of the commands that remove the VM.
func TestStoppedTerminal(t *testing.T) {
	for _, test := range []struct {
		stage  string
		signal syscall.Signal // 0 means Ctrl+C
		left   []string
	}{
		{stage: "editor", left: []string{"work"}},
		{stage: "editor", signal: syscall.SIGTERM, left: []string{"work"}},
		{stage: "probe", signal: syscall.SIGTERM, left: []string{"work"}},
		{stage: "fetch", signal: syscall.SIGTERM},
	} {
		name := test.stage + " Ctrl+C"
		if test.signal != 0 {
			name = test.stage + " SIGTERM"
		}
		t.Run(name, func(t *testing.T) {
			f := setup(t, "flood-"+test.stage)
			var c *console
			if test.stage == "editor" {
				c = f.working(t, sample, "--port", freePort(t))
			} else {
				c = f.console(t, sample, "--port", freePort(t))
			}
			f.wait(t, "waiting")
			c.onlyCtrlQ(t)
			c.press(t, "\x13")
			time.Sleep(100 * time.Millisecond)
			write(f.dir+"/stopped-terminal", "yes")
			time.Sleep(2 * time.Second)
			if f.get("flooded") != "" {
				t.Fatal("control: the log did not block")
			}
			if test.signal != 0 {
				c.cmd.Process.Signal(test.signal)
			} else {
				c.press(t, "\x03")
			}
			gone := func() bool {
				found, _ := filepath.Glob(f.dir + "/*/clonejail-*")
				return len(found) == len(test.left)
			}
			for deadline := time.Now().Add(15 * time.Second); !gone(); time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("nothing removed while the terminal is stopped\n" + f.get("calls"))
				}
			}
			f.left(t, test.left...)
			c.press(t, "\x11")
			if test.signal == 0 {
				c.expect(t, "[y/N] ")
				// Lines after the question would need a moment to appear.
				time.Sleep(300 * time.Millisecond)
				c.press(t, "\n")
			}
			c.end(t)
			_, after, removed := strings.Cut(c.String(), "a warning")
			if !removed || strings.Contains(after, "flood") {
				t.Fatalf("message of the removal shown: %v, log after it: %v", removed, strings.Contains(after, "flood"))
			}
			if test.stage != "fetch" && !strings.Contains(after, "VM deleted") {
				t.Fatal("the result is missing")
			}
		})
	}
}

// A command that ends while the terminal is stopped has a result, and its output only waits.
func TestEndInStoppedTerminal(t *testing.T) {
	for _, test := range []struct {
		stage string
		stop  time.Duration
	}{
		{"fetch", 6 * time.Second}, // longer than downloadLimit, because the download itself was in time
		{"probe", 6 * time.Second}, // longer than probeLimit
	} {
		t.Run(test.stage, func(t *testing.T) {
			f := setup(t, "short-"+test.stage)
			c := f.console(t, sample, "--port", freePort(t))
			f.wait(t, "waiting")
			c.onlyCtrlQ(t)
			c.press(t, "\x13")
			time.Sleep(100 * time.Millisecond)
			write(f.dir+"/stopped-terminal", "yes")
			f.wait(t, "ended")
			time.Sleep(test.stop)
			if lines := strings.Count(c.String(), "short x"); lines == shortLines {
				t.Fatal("control: the log did not block")
			}
			c.press(t, "\x11")
			f.editor(t)
			f.wait(t, "opened")
			if lines := strings.Count(c.String(), "short x"); lines != shortLines {
				t.Errorf("%d of %d lines", lines, shortLines)
			}
			f.left(t, "vm", "work")
			c.press(t, "\x03")
			c.expect(t, "[y/N] ")
			c.press(t, "\n")
			c.end(t)
			if f.states() != "R" {
				t.Error("code not saved", f.states())
			}
		})
	}
}

// The reason of a failure is in the output, so it must appear when the terminal continues.
func TestFailureInStoppedTerminal(t *testing.T) {
	f := setup(t, "short-fetch-fails")
	c := f.console(t, sample, "--port", freePort(t))
	f.wait(t, "waiting")
	c.onlyCtrlQ(t)
	c.press(t, "\x13")
	time.Sleep(100 * time.Millisecond)
	write(f.dir+"/stopped-terminal", "yes")
	f.wait(t, "ended")
	time.Sleep(logLimit + 2*time.Second)
	if strings.Contains(c.String(), "the reason") {
		t.Fatal("control: the log did not block")
	}
	c.press(t, "\x11")
	if status := c.end(t); status != 1 {
		t.Fatal(status, c)
	}
	_, after, found := strings.Cut(c.String(), "fatal: the reason")
	if lines := strings.Count(c.String(), "short x"); lines != shortLines || !found || !strings.Contains(after, "download not finished") {
		t.Errorf("%d of %d lines, reason before the result: %v", lines, shortLines, found)
	}
	f.left(t)
}

// A VM that is not isolated must not wait for the terminal longer than for the check.
func TestFailedProbeInStoppedTerminal(t *testing.T) {
	f := setup(t, "short-probe-fails")
	c := f.console(t, sample, "--port", freePort(t))
	f.wait(t, "waiting")
	c.onlyCtrlQ(t)
	c.press(t, "\x13")
	time.Sleep(100 * time.Millisecond)
	write(f.dir+"/stopped-terminal", "yes")
	f.wait(t, "ended")
	f.left(t, "vm", "work")
	s := f.current(sample)
	for deadline := time.Now().Add(15 * time.Second); f.has(s, "vm"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the VM stays while the terminal is stopped\n" + f.get("calls"))
		}
	}
	if strings.Contains(c.String(), "VM deleted") {
		t.Fatal("control: the terminal was not stopped")
	}
	c.press(t, "\x11")
	if status := c.end(t); status != 1 || !strings.Contains(c.String(), "isolation check failed") || f.get("token") != "" {
		t.Fatal(status, c)
	}
	f.left(t, "work")
	f.status(t, s, saved)
}

// The result of a command must not wait for a process that only inherited the output, also when that one writes.
func TestHelperProcess(t *testing.T) {
	for _, helper := range []string{"silent", "slow", "fast"} {
		for _, name := range []string{"command", "log of a VM"} {
			t.Run(helper+" "+name, func(t *testing.T) {
				setup(t, "helper-"+helper)
				var text strings.Builder
				var out io.Writer = &text
				s := session{messages: newScreen(io.Discard)}
				if name != "command" {
					out = &vmLog{out: newScreen(&text)}
				}
				ended := make(chan error, 1)
				go func() { ended <- s.container(t.Context(), short, out, "system", "status", "--format", "json") }()
				select {
				case err := <-ended:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("waits for the other process")
				}
				if !strings.Contains(text.String(), `{"status":"running"}`) {
					t.Fatalf("output of the command is missing in %d bytes", text.Len())
				}
			})
		}
	}
}

func TestNoQuestionWithoutProof(t *testing.T) {
	f := setup(t, "")
	c := f.working(t, sample, "--port", freePort(t))
	// The VM appears again after every removal.
	s := f.current(sample)
	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for {
			select {
			case <-stop:
				return
			default:
				if !f.has(s, "vm") {
					f.put(s, "vm", nil)
				}
			}
		}
	}()
	c.press(t, "\x03")
	status := c.end(t)
	close(stop)
	<-finished
	if status != 1 || strings.Contains(c.String(), "[y/N]") || !strings.Contains(c.String(), "VM may still be running") {
		t.Fatal(status, c)
	}
	if !f.has(s, "work") || f.states() != "R" {
		t.Fatal("code deleted")
	}
}

func TestOpen(t *testing.T) {
	f := setup(t, "")
	s := f.seed(t, sample, "R", "work")
	port := freePort(t)
	c := f.working(t, "--port", port, "open", "--browser", "firefox", s.title()[:3])
	if got := f.opened(t); !strings.HasPrefix(got, "-na Firefox ") {
		t.Fatal(got)
	}
	first := f.get("token")
	if calls := f.get("calls"); strings.Contains(calls, "volume create") || strings.Contains(calls, "fetch.sh") || !strings.Contains(calls, "probe.js") || !strings.Contains(calls, "app.sock 127.0.0.1:"+port+"\n") {
		t.Fatal(calls)
	}
	f.status(t, s, active)
	if status, _, msg := run("open", s.title()); status != 1 || !strings.Contains(msg, "in use") {
		t.Fatal(status, msg)
	}
	if status, _, msg := run("purge", s.title()); status != 1 || !strings.Contains(msg, "in use") {
		t.Fatal(status, msg)
	}
	c.press(t, "\x03")
	c.expect(t, "[y/N] ")
	c.press(t, "\n")
	c.end(t)
	f.status(t, s, saved)

	// The second time the port comes from the label. The browser is not saved, so it is the default again.
	f.forget("calls")
	c = f.working(t, "reopen", s.title())
	if !strings.Contains(f.get("calls"), "app.sock 127.0.0.1:4300\n") || f.get("token") == first {
		t.Fatal("port or token", f.get("calls"))
	}
	if got := f.opened(t); !strings.HasPrefix(got, "-na Google Chrome ") {
		t.Fatal(got)
	}
	c.press(t, "\x03")
	c.expect(t, "[y/N] ")
	c.press(t, "y\n")
	c.end(t)
	f.left(t)
}

// Version 0.5 knew only the links of GitHub, so it saved this one as a repository. Its code must stay within reach.
func TestOpenOldName(t *testing.T) {
	const url = "https://git.example.com/a/b/pulls/2048"
	f := setup(t, "")
	s := f.seed(t, url, "R", "work")
	old := "2048-" + s.owner[:4]
	f.put(s, "work", map[string]string{"clonejail.name": old})
	if _, out, _ := run("list"); !regexp.MustCompile(`(?m)^` + old + ` +saved `).MatchString(out) {
		t.Fatal(out)
	}
	c := f.working(t, "open", old, "--port", freePort(t))
	c.press(t, "\x03")
	c.expect(t, "[y/N] ")
	c.press(t, "\n")
	c.end(t)
	if !strings.Contains(c.String(), "clonejail open "+old) {
		t.Error("the message has another name", c)
	}
	if status, out := f.answer(t, "y\n", "purge", old); status != 0 {
		t.Fatal(status, out)
	}
	f.left(t)

	// Only this one name is an exception. The links of GitHub had their name in 0.5 already.
	for url, name := range map[string]string{url: "other", "https://github.com/o/x/pull/42": "42"} {
		s := f.seed(t, url, "R", "work")
		f.put(s, "work", map[string]string{"clonejail.name": name + "-" + s.owner[:4]})
		f.status(t, s, unknown)
	}
}

func TestOpenFailures(t *testing.T) {
	for _, fault := range []string{"probe1", "empty", "foreign-vm", "absent"} {
		t.Run(fault, func(t *testing.T) {
			f := setup(t, fault)
			s := f.seed(t, sample, "R", "work")
			status, out, msg := run("open", s.title())
			if status != 1 || strings.Contains(out, "?tkn=") || f.get("opened") != "" || !f.has(s, "work") || read(s.file()) != "R" {
				t.Fatal(status, out, msg)
			}
			if strings.Contains(f.get("calls"), "volume delete") || strings.Contains(f.get("calls"), "volume create") {
				t.Fatal("volume changed")
			}
			if fault == "absent" && (!strings.Contains(msg, "clonejail update") || strings.Contains(f.get("calls"), "build")) {
				t.Fatal(msg)
			}
		})
	}
	t.Run("volume disappears", func(t *testing.T) {
		f := setup(t, "")
		s := f.seed(t, sample, "R")
		if status, _, msg := run("open", "clonejail-"+s.owner); status != 1 || strings.Contains(f.get("calls"), "volume create") {
			t.Fatal(status, msg)
		}
	})
}

// Before the lock, clean --all in another terminal does not see the session and can delete the image. Apple container could then download one.
func TestImageDeletedBeforeLock(t *testing.T) {
	t.Run("open", func(t *testing.T) {
		f := setup(t, "image-deleted-at-lock")
		s := f.seed(t, sample, "R", "work", "vm")
		status, out, msg := run("open", s.title())
		if f.get("current-deleted") == "" {
			t.Fatal("control: the image was not deleted", f.get("calls"))
		}
		if status != 1 || !strings.Contains(msg, "the image is missing") || !strings.Contains(msg, "clonejail update") || strings.Contains(f.get("calls"), "run ") {
			t.Fatal(status, out, msg, f.get("calls"))
		}
		// A refused open changes nothing.
		f.left(t, "work", "vm")
		if read(s.file()) != "R" {
			t.Fatalf("state %q", read(s.file()))
		}
	})
	t.Run("new session", func(t *testing.T) {
		f := setup(t, "")
		s := session{url: sample, owner: strings.ToLower(rand.Text()), port: "4300", state: f.stateDir(), out: newScreen(io.Discard), messages: newScreen(io.Discard)}
		once := syncFile
		t.Cleanup(func() { syncFile = once })
		// The state file is written under the lock, after the first look at the images.
		syncFile = func(file *os.File) error {
			write(f.dir+"/current-deleted", "yes")
			return once(file)
		}
		err := s.start(stops{t.Context(), t.Context()})
		if f.get("current-deleted") == "" {
			t.Fatal("control: the image was not deleted", err)
		}
		if err == nil || !strings.Contains(err.Error(), "the image was deleted in the meantime") || strings.Contains(f.get("calls"), "run ") || strings.Contains(f.get("calls"), "volume create") || strings.Contains(f.get("calls"), "build") {
			t.Fatal(err, f.get("calls"))
		}
		if f.states() != "" {
			t.Fatal("state file remains:", f.states())
		}
	})
}

func TestPick(t *testing.T) {
	f := setup(t, "")
	one := f.seed(t, sample, "R", "work")
	f.seed(t, sample, "R", "work")
	if status, _, msg := run("open", "x-"); status != 1 || !strings.Contains(msg, "more than one") {
		t.Fatal(status, msg)
	}
	if status, _, msg := run("open", "other"); status != 1 || !strings.Contains(msg, "no session") {
		t.Fatal(status, msg)
	}
	s := one
	s.out = newScreen(os.Stderr)
	if e, err := s.pick(t.Context(), one.title()); err != nil || e.owner != one.owner {
		t.Fatal(e.name, err)
	}
	// An exact name wins over a longer one that starts with it.
	long := one
	long.owner = strings.ToLower(rand.Text())
	long.url = sample + "-" + one.owner[:4]
	write(long.file(), "R")
	f.put(long, "work", nil)
	if e, err := s.pick(t.Context(), one.title()); err != nil || e.owner != one.owner {
		t.Fatal(e.name, err)
	}
	if strings.Contains(f.get("calls"), "run ") {
		t.Fatal("started a VM")
	}
}

// kill -9 leaves the resources. Only an unfinished download may lose its volume.
func TestKilled(t *testing.T) {
	t.Run("download", func(t *testing.T) {
		f := setup(t, "hang-fetch")
		c := f.console(t, sample, "--port", freePort(t))
		f.wait(t, "waiting")
		s := f.current(sample)
		f.status(t, s, active)
		c.cmd.Process.Kill()
		c.end(t)
		f.status(t, s, incomplete)
		if status, _, msg := run("open", s.title()); status != 1 || !strings.Contains(msg, "clonejail clean") || read(s.file()) != "C" {
			t.Fatal(status, msg)
		}
		if status, out := f.answer(t, "y\n", "clean"); status != 0 {
			t.Fatal(status, out)
		}
		f.left(t)
		if f.states() != "" {
			t.Fatal("state file remains")
		}

		// A start that Apple container finished late has no state file any more, so only the owner may remove it.
		f.put(s, "fetch", nil)
		f.status(t, s, unknown)
		if status, out, msg := run("clean"); status != 0 || !strings.Contains(out, "Nothing to clean") || !f.has(s, "fetch") {
			t.Fatal(status, out, msg)
		}
		if _, out, _ := run("doctor"); !strings.Contains(out, "container delete --force "+s.name("fetch")) {
			t.Fatal(out)
		}
	})
	t.Run("session", func(t *testing.T) {
		f := setup(t, "")
		c := f.working(t, sample, "--port", freePort(t))
		s := f.current(sample)
		c.cmd.Process.Kill()
		c.end(t)
		f.status(t, s, interrupted)
		if status, out := f.answer(t, "\n", "clean"); status != 0 || !f.has(s, "vm") {
			t.Fatal("removed without consent", status, out)
		}
		if status, out := f.answer(t, "y\n", "clean"); status != 0 {
			t.Fatal(status, out)
		}
		f.left(t, "work")
		if _, err := os.Stat(s.sockets()); !os.IsNotExist(err) {
			t.Fatal("sockets remain")
		}
		f.status(t, s, saved)

		// A start that Apple container finished late
		f.put(s, "vm", nil)
		f.status(t, s, interrupted)
		if status, out := f.answer(t, "y\n", "clean"); status != 0 {
			t.Fatal(status, out)
		}
		f.left(t, "work")

		// open removes the rest of a killed session too
		f.put(s, "vm", nil)
		c = f.working(t, "open", s.title(), "--port", freePort(t))
		c.press(t, "\x03")
		c.expect(t, "[y/N] ")
		c.press(t, "\n")
		c.end(t)
		f.status(t, s, saved)
	})
}

func TestUnknownState(t *testing.T) {
	for name, content := range map[string]string{"empty": "", "CR": "CR", "word": "ready", "other": "X", "lower": "c", "newline": "C\n", "no file": "-", "unreadable": "C"} {
		t.Run(name, func(t *testing.T) {
			f := setup(t, "")
			s := f.seed(t, sample, content, "work", "vm")
			if name == "unreadable" {
				os.Chmod(s.file(), 0)
			}
			f.status(t, s, unknown)
			if status, out, _ := run("clean"); status != 0 || !strings.Contains(out, "Nothing to clean") {
				t.Error("clean offers to delete an unknown state", status, out)
			}
			if status, out, _ := run("purge", "--all"); status != 0 || !strings.Contains(out, "Nothing to purge") || !strings.Contains(out, ": unknown") {
				t.Error("purge offers to delete an unknown state", status, out)
			}
			for _, command := range []string{"open", "purge"} {
				if status, _, msg := run(command, s.title()); status != 1 || !strings.Contains(msg, "unknown") {
					t.Error(command, status, msg)
				}
			}
			f.left(t, "work", "vm")
			if name == "unreadable" {
				os.Chmod(s.file(), 0o600)
			}
			if _, err := os.Stat(s.file()); name == "no file" && !os.IsNotExist(err) {
				t.Error("created the missing file")
			} else if name != "no file" && read(s.file()) != content {
				t.Error("changed the state file")
			}
			if calls := f.get("calls"); strings.Contains(calls, "delete") || strings.Contains(calls, "run ") {
				t.Error(calls)
			}
		})
	}
}

// Labels that do not fit together never lead to a removal.
func TestUnknownLabels(t *testing.T) {
	for _, test := range []struct{ role, key, value string }{
		{"work", "clonejail.owner", "foreign"}, {"vm", "clonejail.owner", "foreign"},
		{"work", "clonejail.role", "vm"}, {"vm", "clonejail.role", "work"},
		{"work", "clonejail.name", "other-abcd"}, {"work", "clonejail.url", "file:///x"}, {"work", "clonejail.port", "80"},
	} {
		for _, content := range []string{"C", "R"} {
			t.Run(test.role+test.key+content, func(t *testing.T) {
				f := setup(t, "")
				s := f.seed(t, sample, content, "work", "vm")
				f.put(s, test.role, map[string]string{test.key: test.value})
				f.status(t, s, unknown)
				for _, args := range [][]string{{"clean"}, {"purge", "--all"}} {
					if _, out, _ := run(args...); !strings.Contains(out, "Nothing to "+args[0]) {
						t.Error(args, out)
					}
				}
				run("purge", "clonejail-"+s.owner)
				run("open", "clonejail-"+s.owner)
				f.left(t, "work", "vm")
				if read(s.file()) != content || strings.Contains(f.get("calls"), "delete") {
					t.Error("changed", f.get("calls"))
				}
			})
		}
	}
}

func TestListError(t *testing.T) {
	for _, fault := range []string{"list", "null", "missing", "duplicate"} {
		t.Run(fault, func(t *testing.T) {
			f := setup(t, fault)
			write(f.dir+"/list-fault", "yes")
			s := f.seed(t, sample, "C", "work", "vm")
			for _, args := range [][]string{{"list"}, {"clean"}, {"purge", s.title()}, {"purge", "--all"}, {"open", s.title()}, {"doctor"}} {
				if status, out, msg := run(args...); status != 1 || strings.Contains(out, "No sessions") {
					t.Error(args, status, out, msg)
				}
			}
			f.left(t, "work", "vm")
			if read(s.file()) != "C" {
				t.Error("state file changed")
			}
		})
	}
}

func failSync(t *testing.T, state byte) *int {
	calls := 0
	real := syncFile
	syncFile = func(f *os.File) error {
		calls++
		if readMark(f) == state {
			return errors.New("simulated disk failure")
		}
		return real(f)
	}
	t.Cleanup(func() { syncFile = real })
	return &calls
}

func TestSyncFailure(t *testing.T) {
	t.Run("C", func(t *testing.T) {
		f := setup(t, "")
		failSync(t, creating)
		status, _, msg := run(sample)
		if status != 1 || !strings.Contains(msg, "simulated") || strings.Contains(f.get("calls"), "volume create") || f.states() != "" {
			t.Fatal(status, msg, f.get("calls"))
		}
	})
	t.Run("R", func(t *testing.T) {
		f := setup(t, "")
		failSync(t, ready)
		status, _, msg := run(sample)
		if status != 1 || !strings.Contains(msg, "the code is kept") || strings.Contains(f.get("calls"), "--network none") {
			t.Fatal(status, msg, f.get("calls"))
		}
		f.left(t, "work")
		// R is readable now, but nobody knows whether it is on the disk.
		s := f.current(sample)
		if status, _, msg = run("open", s.title()); status != 1 || !strings.Contains(msg, "the code is kept") || strings.Contains(f.get("calls"), "--network none") {
			t.Fatal("opened without a durable state", status, msg)
		}
		f.left(t, "work")
	})
	t.Run("R not written", func(t *testing.T) {
		f := setup(t, "")
		real := syncFile
		t.Cleanup(func() { syncFile = real })
		syncFile = func(f *os.File) error {
			if readMark(f) == ready {
				// A full disk can refuse the write itself, then the old byte stays.
				f.WriteAt([]byte{creating}, 0)
				return errors.New("simulated")
			}
			return nil
		}
		status, _, msg := run(sample)
		if status != 1 || !strings.Contains(msg, "simulated") || strings.Contains(msg, "clonejail open") || !strings.Contains(msg, "clonejail clean") || strings.Contains(f.get("calls"), "--network none") {
			t.Fatal(status, msg)
		}
		f.left(t, "work")
		f.status(t, f.current(sample), incomplete)
	})
	t.Run("open writes again", func(t *testing.T) {
		f := setup(t, "probe1")
		s := f.seed(t, sample, "R", "work")
		calls := failSync(t, 0)
		before, _ := os.Stat(s.file())
		time.Sleep(10 * time.Millisecond)
		run("open", s.title())
		after, err := os.Stat(s.file())
		if err != nil || *calls != 1 || !after.ModTime().After(before.ModTime()) || !os.SameFile(before, after) || read(s.file()) != "R" {
			t.Fatal("R not written again", *calls, err)
		}
		if !strings.Contains(f.get("calls"), "--network none") {
			t.Fatal("control: the VM did not start")
		}
	})
}

func TestLock(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		t.Run(map[bool]string{false: "deleted", true: "replaced"}[replaced], func(t *testing.T) {
			f := setup(t, "")
			s := f.seed(t, sample, "R")
			held, err := s.lock(syscall.LOCK_EX)
			if err != nil {
				t.Fatal(err)
			}
			result := make(chan error, 1)
			go func() { _, err := s.lock(syscall.LOCK_EX); result <- err }()
			time.Sleep(200 * time.Millisecond) // it waits with the old file open
			os.Remove(s.file())
			if replaced {
				write(s.file(), "R")
			}
			held.Close()
			if err := <-result; err != errGone {
				t.Fatal("locked a file that is not the state file:", err)
			}
		})
	}
	t.Run("list at the same time", func(t *testing.T) {
		f := setup(t, "")
		s := f.seed(t, sample, "R")
		held, err := s.lock(syscall.LOCK_SH)
		if err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(200*time.Millisecond, func() { held.Close() })
		mine, err := s.lock(syscall.LOCK_EX)
		if err != nil {
			t.Fatal("list looks like a session in use:", err)
		}
		if _, err := s.lock(syscall.LOCK_SH); err != errBusy {
			t.Fatal(err)
		}
		mine.Close()
	})
}

// The state can change while the question waits.
func TestCleanDecidesAgain(t *testing.T) {
	for _, test := range []string{"clean/session starts", "clean/ready", "clean/labels", "clean/file deleted",
		"purge --all/session starts", "purge --all/ready", "purge --all/labels", "purge --all/file deleted"} {
		command, change, _ := strings.Cut(test, "/")
		t.Run(test, func(t *testing.T) {
			f := setup(t, "")
			s := f.seed(t, sample, "C", "work")
			c := f.console(t, strings.Fields(command)...)
			c.expect(t, "[y/N] ")
			switch change {
			case "session starts":
				held, err := s.lock(syscall.LOCK_EX)
				if err != nil {
					t.Fatal(err)
				}
				defer held.Close()
			case "ready":
				write(s.file(), "R")
			case "labels":
				f.put(s, "work", map[string]string{"clonejail.port": "x"})
			case "file deleted":
				os.Remove(s.file())
			}
			c.press(t, "y\n")
			if status := c.end(t); status != 1 {
				t.Error(status, c)
			}
			f.left(t, "work")
			if strings.Contains(f.get("calls"), "delete") {
				t.Error("removed after a change of the state")
			}
			if _, err := os.Stat(s.file()); change == "file deleted" && !os.IsNotExist(err) {
				t.Error("created the missing file")
			}
		})
	}
}

// After a complete use the state is the same as before, but the code can be new.
func TestPurgeAfterUse(t *testing.T) {
	f := setup(t, "")
	s := f.seed(t, sample, "R", "work")
	c := f.console(t, "purge", s.title())
	c.expect(t, "[y/N] ")
	other := f.working(t, "open", s.title(), "--port", freePort(t))
	other.press(t, "\x03")
	other.expect(t, "[y/N] ")
	other.press(t, "\n")
	other.end(t)
	f.status(t, s, saved)
	c.press(t, "y\n")
	if status := c.end(t); status != 1 || !f.has(s, "work") || read(s.file()) != "R" {
		t.Fatal("deleted code that was saved after the question", status, c)
	}
}

// brokenScreen fails at one write or, with 0, at every write, like a terminal whose window is closed.
type brokenScreen struct{ writes, failAt int }

func (b *brokenScreen) Write(p []byte) (int, error) {
	if b.writes++; b.failAt == 0 || b.writes == b.failAt {
		return 0, syscall.EIO
	}
	return len(p), nil
}

func TestAnswer(t *testing.T) {
	long := "y" + strings.Repeat(" ", 99) + "no\n"
	for _, test := range []struct {
		name, keys, want string
		screen           io.Writer
		ok               bool
	}{
		{"complete", "y\n", "y", io.Discard, true},
		{"spaces", " y" + strings.Repeat(" ", 98) + "\n", "y", io.Discard, true},
		{"Enter", "\n", "", io.Discard, true},
		{"no end of the line", "y", "", io.Discard, false},
		{"too long", long, "", io.Discard, false},
		{"question not shown", "y\n", "", &brokenScreen{}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			keys := strings.NewReader(test.keys)
			s := session{in: keys, out: &screen{w: test.screen, tty: true}}
			if answer, ok := s.ask(t.Context(), "? "); answer != test.want || ok != test.ok {
				t.Fatalf("%q %v", answer, ok)
			}
			// The rest of a long line must not reach the shell as a command.
			if test.name == "too long" && keys.Len() != 0 {
				t.Fatalf("%d bytes not read", keys.Len())
			}
		})
	}
}

// Enter accepts the license, so the notice has to be visible as well as the question.
func TestLicenseNotShown(t *testing.T) {
	const none = 99
	for _, failAt := range []int{1, 2, none} {
		master, tty := openTerminal(t)
		defer master.Close()
		defer tty.Close()
		s := session{in: tty, out: &screen{w: &brokenScreen{failAt: failAt}, tty: true}}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for ctx.Err() == nil {
				master.WriteString("\n")
				time.Sleep(20 * time.Millisecond)
			}
		}()
		err := s.license(ctx)
		cancel()
		<-done
		if (err == nil) != (failAt == none) {
			t.Errorf("write %d fails: %v", failAt, err)
		}
	}
}

// A question that nobody can see has no valid answer. /dev/null is a character device too.
func TestInvisibleQuestion(t *testing.T) {
	null, err := os.OpenFile("/dev/null", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	for _, command := range []string{"purge x", "purge --all", "update"} {
		t.Run(command, func(t *testing.T) {
			f := setup(t, "")
			s := f.seed(t, sample, "R", "work")
			args := strings.Fields(command)
			master, tty := openTerminal(t)
			defer master.Close()
			defer tty.Close()
			if !isTerminal(tty) || isTerminal(null) {
				t.Error("wrong detection of a terminal")
			}
			exe, _ := os.Executable()
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, args...)
			cmd.Env = append(os.Environ(), "CJ_CHILD=1")
			var msg strings.Builder
			cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, null, &msg
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				for ctx.Err() == nil {
					master.WriteString("y\n")
					time.Sleep(50 * time.Millisecond)
				}
			}()
			err := cmd.Wait()
			cancel()
			<-done
			if err == nil || !strings.Contains(msg.String(), "terminal") || !f.has(s, "work") || strings.Contains(f.get("calls"), "build ") {
				t.Fatal("accepted an answer to an invisible question", err, msg.String(), f.get("calls"))
			}
		})
	}
}

// An unanswered check of the image is not a missing image.
func TestImageUnknown(t *testing.T) {
	for _, fault := range []string{"image-error", "hang-image"} {
		t.Run(fault, func(t *testing.T) {
			f := setup(t, fault)
			s := f.seed(t, sample, "R", "work")
			for _, args := range [][]string{{sample}, {"open", s.title()}} {
				f.forget("waiting")
				c := f.console(t, args...)
				if fault == "hang-image" {
					f.wait(t, "waiting")
					c.press(t, "\x03")
				}
				// An unexpected license question would wait for a key.
				time.AfterFunc(5*time.Second, func() { c.master.WriteString("n\n") })
				status, out := c.end(t), c.String()
				if status != 1 || strings.Contains(out, "LICENSE") || strings.Contains(out, "clonejail update") || strings.Contains(f.get("calls"), "build ") {
					t.Error(args, status, out)
				}
			}
			f.left(t, "work")
			if fault == "image-error" {
				if status, out, _ := run("doctor"); status != 1 || strings.Contains(out, "is missing") || !strings.Contains(out, "Cannot check the image") {
					t.Error(status, out)
				}
			}
		})
	}
}

// An interrupted question proves nothing, so the service must not look stopped.
func TestServiceUnknown(t *testing.T) {
	for _, test := range []struct{ fault, system, waits, command, want string }{
		{"hang-status", "", "waiting", "list", "stopped by signal: interrupt"},
		{"hang-status", "", "waiting", sample, "stopped by signal: interrupt"},
		{"hang-status", "", "waiting", "doctor", "Stopped, the check is not complete."},
		{"", "hang", "asked", "doctor", "Stopped, the check is not complete."},
	} {
		t.Run(test.command+" "+test.waits, func(t *testing.T) {
			f := setup(t, test.fault)
			t.Setenv("CJ_DEFAULT_BROWSER", test.system)
			c := f.console(t, test.command)
			f.wait(t, test.waits)
			c.press(t, "\x03")
			status, out := c.end(t), c.String()
			if status != 1 || !strings.Contains(out, test.want) {
				t.Errorf("status %d, want %q in %s", status, test.want, out)
			}
			for _, wrong := range []string{"system start", "not running", "is ready", "not ready"} {
				if strings.Contains(out, wrong) {
					t.Errorf("%q after Ctrl+C in %s", wrong, out)
				}
			}
			// Doctor asks macOS before the service, so its answer about the browser would be wrong too.
			if test.waits == "asked" && strings.Contains(out, "Browsers") {
				t.Error("a browser without the answer of macOS", out)
			}
		})
	}
}

func TestClean(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	f := setup(t, "")
	keep := f.seed(t, sample, "R", "work")
	broken := f.seed(t, "https://example.com/o/broken", "C", "work", "fetch")
	left := f.seed(t, "https://example.com/o/left", "R", "work", "vm")
	rest := f.seed(t, "https://example.com/o/rest", "R")
	if status, _, msg := run("clean"); status != 1 || !strings.Contains(msg, "needs a terminal") || strings.Contains(f.get("calls"), "delete") {
		t.Fatal(status, msg)
	}
	if status, out := f.answer(t, "y\n", "clean"); status != 0 || strings.Contains(out, keep.title()) || strings.Count(out, "[y/N]") != 1 {
		t.Fatal(status, out)
	} else {
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, "the code is kept") != strings.HasPrefix(line, "  "+left.title()+"  ") {
				t.Errorf("wrong announcement: %q", line)
			}
		}
	}
	if !f.has(keep, "work") || !f.has(left, "work") || f.has(left, "vm") || f.has(broken, "work") || f.has(broken, "fetch") {
		t.Fatal(f.get("calls"))
	}
	for _, s := range []session{broken, rest} {
		if _, err := os.Stat(s.file()); !os.IsNotExist(err) {
			t.Error("state file remains")
		}
	}
	f.status(t, left, saved)
	if status, out := f.answer(t, "n\n", "purge", keep.title()); status != 0 || !f.has(keep, "work") {
		t.Fatal(status, out)
	}
	if status, out := f.answer(t, "y\n", "purge", keep.title()); status != 0 || f.has(keep, "work") || !f.has(left, "work") {
		t.Fatal(status, out)
	}

	// The file stays until the volume is really gone.
	t.Setenv("CJ_FAULT", "keep-work")
	if status, out := f.answer(t, "y\n", "purge", left.title()); status != 1 || !strings.Contains(out, "container volume delete clonejail-") || read(left.file()) != "R" {
		t.Fatal(status, out)
	}
}

const (
	oldTag   = "clonejail:0123456789ab"
	olderTag = "clonejail:ba9876543210"
	oldDate  = "2026-01-02T00:00:00Z" // before the current image of the fake
	newDate  = "2026-01-11T00:00:00Z"
)

// image adds an image as a build of clonejail leaves it. The current one always exists in the fake.
func (f fixture) image(tag, built string) {
	f.putImage(fakeImage{fakeRepository + tag, "sha256:" + tag, built, fakeRepository + tag, built})
}

func (f fixture) putImage(one fakeImage) {
	text, _ := json.Marshal(one)
	write(f.dir+"/images/"+filepath.Base(one.Name), string(text))
}

func (f fixture) hasTag(tag string) bool { return f.get("images/"+tag) != "" }

// use says which image a container of the fake was started from.
func (f fixture) use(s session, role, image string) { write(f.dir+"/image-of-"+s.name(role), image) }

func TestCleanImages(t *testing.T) {
	t.Setenv("TZ", "Asia/Tokyo") // the program shows the local time, 9 hours after UTC
	t.Setenv("NO_COLOR", "1")
	f := setup(t, "")
	f.image(oldTag, oldDate)
	f.image(olderTag, "2026-01-01T00:00:00Z")
	keep := f.seed(t, sample, "R", "work")
	broken := f.seed(t, "https://example.com/o/broken", "C", "work", "fetch")
	if status, _, msg := run("clean"); status != 1 || !strings.Contains(msg, "needs a terminal") || strings.Contains(f.get("calls"), "delete") {
		t.Fatal("without a terminal:", status, msg)
	}
	if status, out := f.answer(t, "n\n", "clean"); status != 0 || !strings.Contains(out, "Nothing removed.") || strings.Contains(f.get("calls"), "delete") {
		t.Fatal("answer no:", status, out)
	}
	status, out := f.answer(t, "y\n", "clean")
	if status != 0 || strings.Count(out, "[y/N]") != 1 || f.hasTag(oldTag) || f.hasTag(olderTag) {
		t.Fatal(status, out, f.get("calls"))
	}
	list, result, _ := strings.Cut(out, "[y/N]")
	for tag, date := range map[string]string{oldTag: "2026-01-02 09:00", olderTag: "2026-01-01 09:00"} {
		if !strings.Contains(list, "\n  "+tag+"  "+date+"  687 MB\r\n") || !strings.Contains(result, "Removed "+tag) {
			t.Errorf("%s not announced or not reported: %s", tag, out)
		}
	}
	if strings.Index(list, olderTag) > strings.Index(list, oldTag) {
		t.Error("the oldest image is not the first one:", out)
	}
	if !strings.Contains(list, "\n  All images of Apple container use 28.6 GB, unpacked copies included.\r\n") {
		t.Error("no space above the question:", out)
	}
	if strings.Contains(out, "may not be free") {
		t.Error("warning without a reason:", out)
	}
	// The code of an unfinished download goes too, the saved code never.
	if f.has(broken, "work") || f.has(broken, "fetch") || !f.has(keep, "work") || read(keep.file()) != "R" {
		t.Error(f.get("calls"))
	}
	if status, out, msg := run("clean"); status != 0 || !strings.Contains(out, "Nothing to clean") {
		t.Error("second run:", status, out, msg)
	}

	// The sizes only inform, so without them the images can still be deleted.
	for fault, want := range map[string]string{
		"df-fail": "Cannot check the space of the images: exit status 1", "df-empty": "Cannot check the space of the images: no size",
		"images-no-size": "  2026-01-02 09:00  unknown\r\n",
	} {
		t.Run(fault, func(t *testing.T) {
			f := setup(t, fault)
			f.image(oldTag, oldDate)
			status, out := f.answer(t, "y\n", "clean")
			if list, _, _ := strings.Cut(out, "[y/N]"); status != 0 || !strings.Contains(list, want) || f.hasTag(oldTag) {
				t.Fatal(status, out)
			}
		})
	}

	t.Run("image stays", func(t *testing.T) {
		f := setup(t, "keep-image")
		f.image(oldTag, oldDate)
		f.image(olderTag, oldDate)
		status, out := f.answer(t, "y\n", "clean")
		if status != 1 || strings.Contains(out, "Removed ") || strings.Count(f.get("calls"), "image delete ") != 2 {
			t.Fatal(status, out)
		}
		for _, tag := range []string{oldTag, olderTag} {
			if !strings.Contains(out, "container image delete "+tag) {
				t.Errorf("no command for %s: %s", tag, out)
			}
		}
	})
}

// Each case has a second old image. Its removal shows that clean reached the images at all.
func TestCleanKeepsImages(t *testing.T) {
	const old = fakeRepository + oldTag
	for name, change := range map[string]func(t *testing.T, f fixture) (kept string){
		"built from the cache": func(t *testing.T, f fixture) string {
			f.putImage(fakeImage{fakeRepository + "clonejail:aaaaaaaaaaaa", "sha256:a", newDate, "", oldDate})
			return "clonejail:aaaaaaaaaaaa"
		},
		"no date": func(t *testing.T, f fixture) string {
			f.putImage(fakeImage{fakeRepository + "clonejail:aaaaaaaaaaaa", "sha256:a", "", "", oldDate})
			return "clonejail:aaaaaaaaaaaa"
		},
		"other tag": func(t *testing.T, f fixture) string { f.image("clonejail:mine", oldDate); return "clonejail:mine" },
		"other server": func(t *testing.T, f fixture) string {
			f.putImage(fakeImage{"ghcr.io/library/" + oldTag, "sha256:x", oldDate, "", oldDate})
			return oldTag
		},
		"used by a container": func(t *testing.T, f fixture) string {
			f.image(oldTag, oldDate)
			write(f.dir+"/stopped", "yes")
			f.use(f.seed(t, sample, "-", "vm"), "vm", old+" sha256:x")
			return oldTag
		},
		"used under another name": func(t *testing.T, f fixture) string {
			f.image(oldTag, oldDate)
			f.use(f.seed(t, sample, "-", "vm"), "vm", "docker.io/library/mine:1 sha256:"+oldTag)
			return oldTag
		},
		"used by an active session": func(t *testing.T, f fixture) string {
			f.image(oldTag, oldDate)
			s := f.seed(t, sample, "C", "work", "fetch")
			f.use(s, "fetch", old+" sha256:x")
			f.occupy(t, s)
			return oldTag
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t, "")
			kept := change(t, f)
			f.image(olderTag, oldDate)
			status, out := f.answer(t, "y\n", "clean")
			if status != 0 || !f.hasTag(kept) || f.hasTag(olderTag) || strings.Contains(out, "Removed "+kept) {
				t.Fatal(status, out, f.get("calls"))
			}
		})
	}

	// Apple container looks for the name of the build first, so it could delete the second tag.
	t.Run("second tag", func(t *testing.T) {
		f := setup(t, "")
		f.image(oldTag, oldDate)
		f.putImage(fakeImage{fakeRepository + "clonejail:aaaaaaaaaaaa", "sha256:" + oldTag, oldDate, old, oldDate})
		f.image(olderTag, oldDate)
		if status, out := f.answer(t, "y\n", "clean"); status != 0 || !f.hasTag(oldTag) || !f.hasTag("clonejail:aaaaaaaaaaaa") || f.hasTag(olderTag) {
			t.Fatal(status, out, f.get("calls"))
		}
	})

	t.Run("no current image", func(t *testing.T) {
		f := setup(t, "absent")
		f.image(oldTag, oldDate)
		if status, out, msg := run("clean"); status != 0 || !strings.Contains(out, "Nothing to clean") || !f.hasTag(oldTag) {
			t.Fatal(status, out, msg)
		}
		t.Setenv("CJ_FAULT", "")
		if _, _, msg := run("clean"); !strings.Contains(msg, "needs a terminal") {
			t.Fatal("control:", msg)
		}
	})
}

func TestCleanAll(t *testing.T) {
	const newTag, undated = "clonejail:aaaaaaaaaaaa", "clonejail:bbbbbbbbbbbb"
	prepare := func(t *testing.T, fault string) fixture {
		t.Helper()
		f := setup(t, fault)
		t.Setenv("NO_COLOR", "1")
		write(f.dir+"/all-images", "yes") // the fake refuses to delete the current image without it
		f.image(oldTag, oldDate)
		return f
	}
	current := func(f fixture) bool { return f.get("current-deleted") == "" }

	t.Run("all", func(t *testing.T) {
		f := prepare(t, "")
		f.image(newTag, newDate)
		f.putImage(fakeImage{fakeRepository + undated, "sha256:b", "", "", oldDate})
		f.image("clonejail:mine", oldDate)
		keep := f.seed(t, sample, "R", "work")
		broken := f.seed(t, "https://example.com/o/broken", "C", "work")
		if status, _, msg := run("clean", "--all"); status != 1 || !strings.Contains(msg, "needs a terminal") || strings.Contains(f.get("calls"), "delete") {
			t.Fatal("without a terminal:", status, msg)
		}
		if status, out := f.answer(t, "n\n", "clean", "--all"); status != 0 || !strings.Contains(out, "Nothing removed.") || strings.Contains(f.get("calls"), "delete") {
			t.Fatal("answer no:", status, out)
		}
		status, out := f.answer(t, "y\n", "clean", "--all")
		list, result, _ := strings.Cut(out, "[y/N]")
		for tag, reason := range map[string]string{oldTag: "687 MB\r\n", imageTag(): "current image", newTag: "built later", undated: "no date"} {
			if !regexp.MustCompile("\n  "+tag+"  .*"+reason).MatchString(list) || !strings.Contains(result, "Removed "+tag) {
				t.Errorf("%s not announced or not reported: %s", tag, out)
			}
		}
		if status != 0 || !strings.Contains(list, "Remove 4 images of clonejail and the leftovers of 1 session?") {
			t.Error(status, out)
		}
		if current(f) || f.hasTag(oldTag) || f.hasTag(newTag) || f.hasTag(undated) || !f.hasTag("clonejail:mine") || strings.Contains(f.get("calls"), "delete --force docker.io/library/node") {
			t.Error("wrong images deleted:", f.get("calls"))
		}
		if !f.has(keep, "work") || read(keep.file()) != "R" || f.has(broken, "work") {
			t.Error("wrong code deleted:", f.get("calls"))
		}
		if status, out, msg := run("clean", "--all"); status != 0 || !strings.Contains(out, "Nothing to clean") {
			t.Error("second run:", status, out, msg)
		}
	})

	// Without the current image or its date, clean cannot tell which images are old. With --all this does not matter.
	for _, fault := range []string{"absent", "images-current-date"} {
		t.Run(fault, func(t *testing.T) {
			f := prepare(t, fault)
			if status, out := f.answer(t, "y\n", "clean", "--all"); status != 0 || f.hasTag(oldTag) || strings.Contains(out, "Without the current image") != (fault != "absent") {
				t.Fatal(status, out)
			}
		})
	}

	// Each case has the old image too. Its removal shows that clean reached the images at all.
	for name, test := range map[string]struct {
		change func(t *testing.T, f fixture)
		want   []string // the reasons
		kept   []string
	}{
		"used by a container": {func(t *testing.T, f fixture) {
			f.image(newTag, newDate)
			f.use(f.seed(t, sample, "-", "vm"), "vm", fakeRepository+newTag+" sha256:x")
		}, []string{"Kept " + newTag + ": a container uses it"}, []string{newTag}},
		"used under another name": {func(t *testing.T, f fixture) {
			f.image(newTag, newDate)
			f.use(f.seed(t, sample, "-", "vm"), "vm", "docker.io/library/mine:1 sha256:"+newTag)
		}, []string{"Kept " + newTag + ": a container uses it"}, []string{newTag}},
		"second tag": {func(t *testing.T, f fixture) {
			f.image(newTag, newDate)
			f.putImage(fakeImage{fakeRepository + "mine:1", "sha256:" + newTag, newDate, fakeRepository + newTag, newDate})
		}, []string{"Kept " + newTag + ": it has a second tag, mine:1"}, []string{newTag, "mine:1"}},
		"second tag of clonejail": {func(t *testing.T, f fixture) {
			f.image(newTag, newDate)
			f.putImage(fakeImage{fakeRepository + undated, "sha256:" + newTag, newDate, fakeRepository + newTag, newDate})
		}, []string{"Kept " + newTag + ": it has a second tag, " + undated, "Kept " + undated + ": it is a second tag of " + newTag}, []string{newTag, undated}},
	} {
		t.Run(name, func(t *testing.T) {
			f := prepare(t, "")
			test.change(t, f)
			status, out := f.answer(t, "y\n", "clean", "--all")
			list, _, _ := strings.Cut(out, "[y/N]")
			if status != 0 || current(f) || f.hasTag(oldTag) {
				t.Fatal(status, out, f.get("calls"))
			}
			for _, want := range test.want {
				if !strings.Contains(list, want) {
					t.Errorf("no %q in %s", want, list)
				}
			}
			for _, tag := range test.kept {
				if !f.hasTag(tag) || strings.Contains(out, "Removed "+tag) {
					t.Errorf("%s deleted: %s", tag, f.get("calls"))
				}
			}
		})
	}

	t.Run("nothing left", func(t *testing.T) {
		f := prepare(t, "absent")
		f.use(f.seed(t, sample, "-", "vm"), "vm", fakeRepository+oldTag+" sha256:x")
		if status, out, msg := run("clean", "--all"); status != 0 || !strings.Contains(out, "Kept "+oldTag) || !strings.Contains(out, "Nothing to clean") || !f.hasTag(oldTag) {
			t.Fatal(status, out, msg)
		}
	})

	for _, test := range []string{"images-fail", "images-current-unreadable", "container without image", "active session without VM"} {
		t.Run(test, func(t *testing.T) {
			f := prepare(t, "")
			switch test {
			case "container without image":
				f.use(f.seed(t, sample, "-", "vm"), "vm", "unclear")
			case "active session without VM":
				f.occupy(t, f.seed(t, sample, "R", "work"))
			default:
				t.Setenv("CJ_FAULT", test)
			}
			broken := f.seed(t, "https://example.com/o/broken", "C", "work")
			status, out := f.answer(t, "y\n", "clean", "--all")
			if status != 1 || f.has(broken, "work") || !strings.Contains(out, "no image was deleted") || strings.Contains(out, "clean\r\n") {
				t.Error(status, out)
			}
			if !f.hasTag(oldTag) || !current(f) || strings.Contains(f.get("calls"), "image delete") {
				t.Error("deleted without knowledge")
			}
		})
	}

	// After a crash and an update, open removes a VM with an old image under its lock. Then it starts one with the current image.
	for _, when := range []string{"before the list", "during the question"} {
		t.Run("active session with an old VM "+when, func(t *testing.T) {
			f := prepare(t, "")
			f.image(newTag, newDate)
			s := f.seed(t, sample, "R", "work", "vm")
			f.use(s, "vm", fakeRepository+oldTag+" sha256:"+oldTag)
			if when == "before the list" {
				f.occupy(t, s)
			}
			c := f.console(t, "clean", "--all")
			c.expect(t, "[y/N] ")
			want, wanted := "Kept "+imageTag()+": an active session can need it", 0
			if when == "during the question" {
				f.occupy(t, s)
				want, wanted = imageTag()+": the image was used or changed", 1
			}
			c.press(t, "y\n")
			status := c.end(t)
			if !current(f) || !strings.Contains(c.String(), want) {
				t.Fatal("current image not kept:", status, c, f.get("calls"))
			}
			// The other image shows that clean reached the images at all.
			if f.hasTag(newTag) || !f.hasTag(oldTag) || !f.has(s, "vm") {
				t.Fatal("wrong images deleted:", c, f.get("calls"))
			}
			if status != wanted {
				t.Fatal(status, c)
			}
		})
	}

	t.Run("container starts", func(t *testing.T) {
		f := prepare(t, "")
		s := f.seed(t, sample, "R", "work")
		c := f.console(t, "clean", "--all")
		c.expect(t, "[y/N] ")
		f.put(s, "vm", nil) // it uses the current image
		c.press(t, "y\n")
		if status := c.end(t); status != 1 || !current(f) || f.hasTag(oldTag) || !strings.Contains(c.String(), imageTag()+": the image was used or changed") {
			t.Fatal(status, c, f.get("calls"))
		}
	})
}

// occupy holds the lock like a session in another terminal.
func (f fixture) occupy(t *testing.T, s session) {
	t.Helper()
	held, err := s.lock(syscall.LOCK_EX)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { held.Close() })
}

type writerFunc func(p []byte) (int, error)

func (w writerFunc) Write(p []byte) (int, error) { return w(p) }

// A stopped terminal blocks the message of the deletion. If the program waited for it, the limit of the confirmation could pass.
func TestCleanImageMessages(t *testing.T) {
	f := setup(t, "image-message")
	f.image(oldTag, oldDate)
	calls := ""
	messages := writerFunc(func(p []byte) (int, error) {
		if strings.Contains(string(p), "Reclaimed") {
			calls = f.get("calls")
		}
		return len(p), nil
	})
	s := session{state: f.stateDir(), out: newScreen(io.Discard), messages: &screen{w: messages}}
	images, err := s.images(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if removed, err := s.removeImage(images[fakeRepository+oldTag], false); !removed || err != nil {
		t.Fatal(removed, err)
	}
	if calls == "" {
		t.Fatal("control: the message was not shown")
	}
	if _, after, _ := strings.Cut(calls, "image delete "); !strings.Contains(after, "image list --format json") {
		t.Fatal("the message came before the confirmation:", calls)
	}
}

// At the question about the code the session is active, but its VM is already gone.
func TestCleanDuringQuestion(t *testing.T) {
	f := setup(t, "")
	c := f.working(t, sample, "--port", freePort(t))
	s := f.current(sample)
	c.press(t, "\x03")
	c.expect(t, "[y/N] ")
	f.status(t, s, active)
	if status, out, msg := run("clean"); status != 0 || !strings.Contains(out, "Nothing to clean") {
		t.Error("no old image:", status, out, msg)
	}
	f.image(oldTag, oldDate)
	if status, out, msg := run("clean"); status != 1 || strings.Contains(out, "Nothing to clean") || !strings.Contains(msg, s.title()) || !strings.Contains(msg, "waits for an answer") {
		t.Error("old image:", status, out, msg)
	}
	c.press(t, "\n")
	c.end(t)
	if status, out := f.answer(t, "y\n", "clean"); status != 0 || f.hasTag(oldTag) || !f.has(s, "work") {
		t.Error("after the answer:", status, out)
	}
}

func TestCleanImagesUnknown(t *testing.T) {
	for _, test := range []string{"images-fail", "images-null", "images-duplicate", "images-incomplete", "images-type", "images-date", "images-current-unreadable", "images-old-unreadable", "images-current-date", "container without image", "active session without VM"} {
		t.Run(test, func(t *testing.T) {
			f := setup(t, "")
			f.image(oldTag, oldDate)
			if _, _, msg := run("clean"); !strings.Contains(msg, "needs a terminal") {
				t.Fatal("control:", msg)
			}
			switch test {
			case "container without image":
				f.use(f.seed(t, sample, "-", "vm"), "vm", "unclear")
			case "active session without VM":
				f.occupy(t, f.seed(t, sample, "R", "work"))
			default:
				t.Setenv("CJ_FAULT", test)
			}
			if status, out, msg := run("clean"); status != 1 || strings.Contains(out, "Nothing to clean") || !strings.Contains(msg, "no image was deleted") {
				t.Error(status, out, msg)
			}
			// The sessions do not depend on the images.
			broken := f.seed(t, "https://example.com/o/broken", "C", "work")
			status, out := f.answer(t, "n\n", "clean")
			if list, _, _ := strings.Cut(out, "[y/N]"); status != 0 || !f.has(broken, "work") || !strings.Contains(list, "old images were not checked") {
				t.Error("answer no:", status, out)
			}
			status, out = f.answer(t, "y\n", "clean")
			if status != 1 || f.has(broken, "work") || !strings.Contains(out, "no image was deleted") {
				t.Error(status, out)
			}
			if !f.hasTag(oldTag) || strings.Contains(f.get("calls"), "image delete") {
				t.Error("deleted without knowledge")
			}
		})
	}
}

func TestCleanImagesAgain(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		kept   bool
	}{
		{"container starts", 1, true}, {"session starts", 1, true}, {"list fails", 1, true},
		{"rebuilt", 1, true}, {"replaced with the same date", 1, true},
		{"disappears", 0, false}, {"disappears during the deletion", 0, false}, {"not confirmed", 1, false},
		{"unreadable after the deletion", 1, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fault := map[string]string{"disappears during the deletion": "image-vanishes", "not confirmed": "images-null-later", "unreadable after the deletion": "images-unreadable-later"}[test.name]
			f := setup(t, fault)
			f.image(oldTag, oldDate)
			s := f.seed(t, sample, "R", "work")
			c := f.console(t, "clean")
			c.expect(t, "[y/N] ")
			switch test.name {
			case "container starts":
				f.put(s, "vm", nil)
				f.use(s, "vm", fakeRepository+oldTag+" sha256:x")
			case "session starts":
				f.occupy(t, s)
			case "list fails":
				write(f.dir+"/images-fail", "yes")
			case "rebuilt": // the current one was built again too, but later
				f.image(oldTag, "2026-01-03T00:00:00Z")
			case "replaced with the same date":
				f.putImage(fakeImage{fakeRepository + oldTag, "sha256:replaced", oldDate, fakeRepository + oldTag, oldDate})
			case "disappears":
				os.Remove(f.dir + "/images/" + oldTag)
			}
			c.press(t, "y\n")
			if status := c.end(t); status != test.status || f.hasTag(oldTag) != test.kept {
				t.Fatal(status, c, f.get("calls"))
			}
			if strings.Contains(f.get("calls"), "image delete") != (fault != "") {
				t.Fatal(f.get("calls"))
			}
			// The image is gone, but the command failed.
			if strings.Contains(c.String(), "may not be free") != (fault == "image-vanishes") {
				t.Fatal(c)
			}
			if strings.Contains(c.String(), "Removed ") != (fault == "image-vanishes") {
				t.Fatal(c)
			}
		})
	}
}

// The reason is the same for all images, so it appears once. Each image that stays is named.
func TestCleanImagesOneReason(t *testing.T) {
	f := setup(t, "")
	f.image(oldTag, oldDate)
	f.image(olderTag, oldDate)
	s := f.seed(t, sample, "R", "work")
	c := f.console(t, "clean")
	c.expect(t, "[y/N] ")
	f.occupy(t, s)
	c.press(t, "y\n")
	status := c.end(t)
	_, result, _ := strings.Cut(c.String(), "[y/N]")
	if status != 1 || strings.Count(result, "is active without a VM") != 1 || !strings.Contains(result, oldTag) || !strings.Contains(result, olderTag) || !f.hasTag(oldTag) || !f.hasTag(olderTag) {
		t.Fatal(status, c)
	}
}

// The completions and scripts read stdout, so a warning of Apple container must not get into the table.
func TestListWarning(t *testing.T) {
	f := setup(t, "list-warning")
	s := f.seed(t, sample, "R", "work")
	status, out, msg := run("list")
	if status != 0 || !strings.Contains(out, s.title()) || strings.Contains(out, "a warning") || !strings.Contains(msg, "a warning\n") {
		t.Fatalf("status %d, stdout %q, stderr %q", status, out, msg)
	}
}

// Only stdout has the result, so a warning that nobody reads must not stop the command.
func TestListWarningUnread(t *testing.T) {
	f := setup(t, "list-warning")
	s := f.seed(t, sample, "R", "work")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	defer w.Close()
	exe, _ := os.Executable()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	// A separate process, because Go raises SIGPIPE only for the real descriptors of stdout and stderr.
	cmd := exec.CommandContext(ctx, exe, "list")
	cmd.Env = append(os.Environ(), "CJ_CHILD=1")
	cmd.Stderr = w
	if out, err := cmd.Output(); err != nil || !strings.Contains(string(out), s.title()) {
		t.Fatalf("%v, stdout %q", err, out)
	}
}

// A script must be able to tell an interrupted question from the answer no.
func TestInterruptedQuestion(t *testing.T) {
	for _, command := range []string{"clean", "clean --all", "purge --all", "purge"} {
		t.Run(command, func(t *testing.T) {
			f := setup(t, "")
			s := f.seed(t, sample, "R", "work", "vm")
			args := strings.Fields(command)
			if command == "purge" {
				args = append(args, s.title())
			}
			if status, out := f.answer(t, "n\n", args...); status != 0 || !strings.Contains(out, "Nothing removed.") {
				t.Fatal("control:", status, out)
			}
			status, out := f.answer(t, "\x03", args...)
			if status != 1 || !strings.Contains(out, "Nothing removed.") || !strings.Contains(out, "stopped by signal: interrupt") {
				t.Fatal(status, out)
			}
			f.left(t, "work", "vm")
		})
	}
}

// A warning that cannot be shown must not turn a good list into a failed one, because then the VM would stay.
func TestCleanupWithoutScreen(t *testing.T) {
	f := setup(t, "list-warning")
	s := f.seed(t, sample, "R", "work", "vm")
	broken := &brokenScreen{}
	s.messages = &screen{w: broken}
	if err := s.removeVMs(); err != nil || f.has(s, "vm") || !f.has(s, "work") {
		t.Fatal("VM not removed", err)
	}
	if broken.writes == 0 {
		t.Fatal("control: no warning was written")
	}
}

// The question says "listed sessions", so an answer is worth nothing without the list.
func TestListNotShown(t *testing.T) {
	const none = 99
	for _, command := range []string{"purge", "clean"} {
		for _, failAt := range []int{1, 2, none} { // the list, the question
			f := setup(t, "")
			var all []session
			if command == "purge" {
				all = append(all, f.seed(t, "https://example.com/o/one", "R", "work"), f.seed(t, "https://example.com/o/two", "R", "work"))
			} else {
				all = append(all, f.seed(t, "https://example.com/o/one", "C", "work"))
				f.image(oldTag, oldDate)
			}
			master, tty := openTerminal(t)
			defer master.Close()
			defer tty.Close()
			s := all[0]
			s.in, s.out = tty, &screen{w: &brokenScreen{failAt: failAt}, tty: true}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			done := make(chan struct{})
			go func() {
				defer close(done)
				for ctx.Err() == nil {
					master.WriteString("y\n")
					time.Sleep(20 * time.Millisecond)
				}
			}()
			var err error
			if command == "purge" {
				err = s.purge(stops{ctx, ctx}, allSessions)
			} else {
				err = s.clean(stops{ctx, ctx}, false)
			}
			cancel()
			<-done
			// The second write is the question, which counts as no.
			if (err != nil) != (failAt < 2) {
				t.Errorf("%s, write %d fails: %v", command, failAt, err)
			}
			for _, one := range all {
				if f.has(one, "work") != (failAt != none) {
					t.Errorf("%s, write %d fails: code of %s kept: %v", command, failAt, one.title(), f.has(one, "work"))
				}
			}
			if command == "clean" && f.hasTag(oldTag) != (failAt != none) {
				t.Errorf("write %d fails: image kept: %v", failAt, f.hasTag(oldTag))
			}
		}
	}
}

func TestPurgeAll(t *testing.T) {
	f := setup(t, "")
	var gone []session
	for name, roles := range map[string][]string{"saved": {"work"}, "left": {"work", "vm"}} {
		gone = append(gone, f.seed(t, "https://example.com/o/"+name, "R", roles...))
	}
	gone = append(gone, f.seed(t, "https://example.com/o/half", "C", "work", "fetch"))
	busy := f.seed(t, "https://example.com/o/busy", "R", "work")
	used := f.seed(t, "https://example.com/o/a-used", "R", "work")
	odd := f.seed(t, "https://example.com/o/odd", "-", "work")
	held, err := busy.lock(syscall.LOCK_EX)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	if status, out := f.answer(t, "\n", "purge", "--all"); status != 0 || !strings.Contains(out, "Nothing removed") || strings.Contains(f.get("calls"), "delete") {
		t.Fatal(status, out)
	}
	c := f.console(t, "purge", "--all")
	c.expect(t, "[y/N] ")
	if out := c.String(); strings.Count(out, "[y/N]") != 1 || !strings.Contains(out, "(4)") || !strings.Contains(out, "Skipped "+busy.title()+": active") || !strings.Contains(out, "Skipped "+odd.title()+": unknown") {
		t.Fatal(out)
	}
	// Somebody used the first one after the list was shown. It must not stop the removal of the others.
	time.Sleep(10 * time.Millisecond)
	write(used.file(), "R")
	c.press(t, "y\n")
	if status := c.end(t); status != 1 || !strings.Contains(c.String(), used.title()+": the session was used") {
		t.Fatal(status, c)
	}
	for _, s := range gone {
		if _, err := os.Stat(s.file()); f.has(s, "work") || f.has(s, "vm") || f.has(s, "fetch") || !os.IsNotExist(err) {
			t.Errorf("%s remains", s.title())
		}
	}
	for _, s := range []session{busy, used, odd} {
		if !f.has(s, "work") {
			t.Errorf("deleted %s", s.title())
		}
	}
}

func TestUpdate(t *testing.T) {
	for _, test := range []struct {
		name, fault, keys string
		status            int
	}{
		{"Enter", "", "\n", 0}, {"y", "", "y\n", 0}, {"Y", "", "Y\n", 0},
		{"n", "", "n\n", 1}, {"other", "", "what\n", 1}, {"end of input", "", "\x04", 1}, {"Ctrl+C", "", "\x03", 1},
		{"failed build", "build", "\n", 1}, {"builder stays", "builder-stays", "\n", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := setup(t, test.fault)
			s := f.seed(t, sample, "R", "work")
			c := f.console(t, "update")
			c.expect(t, "[Y/n] ")
			if !strings.Contains(c.String(), "https://code.visualstudio.com/license/server") {
				t.Fatal("no link to the license")
			}
			if strings.Contains(f.get("calls"), "build") {
				t.Fatal("build before consent")
			}
			c.press(t, test.keys)
			if status := c.end(t); status != test.status {
				t.Fatal(status, c)
			}
			calls := f.get("calls")
			built := test.status == 0 || test.fault == "build"
			if strings.Contains(calls, "build ") != built || strings.Contains(calls, "image delete") || !f.has(s, "work") {
				t.Fatal(calls)
			}
			if built && !strings.Contains(calls, "--no-cache --pull -t "+imageTag()) {
				t.Fatal(calls)
			}
		})
	}
}

// The reason is the key of the user, and not what it did to the command.
func TestInterruptedUpdate(t *testing.T) {
	f := setup(t, "hang-build")
	c := f.console(t, "update")
	c.expect(t, "[Y/n] ")
	c.press(t, "\n")
	f.wait(t, "waiting")
	c.press(t, "\x03")
	status, out := c.end(t), c.String()
	if status != 1 || !strings.Contains(out, "the image was not updated: stopped by signal: interrupt") || strings.Contains(out, "context canceled") || strings.Contains(out, "signal: terminated") {
		t.Fatal(status, out)
	}
}

// A program on the Mac keeps its port, also when it listens on all addresses or only on IPv6.
func TestBusyPort(t *testing.T) {
	for _, address := range []string{"127.0.0.1:0", "0.0.0.0:0", "[::1]:0"} {
		t.Run(address, func(t *testing.T) {
			f := setup(t, "")
			mine, err := net.Listen("tcp", address)
			if err != nil {
				t.Fatal(err)
			}
			defer mine.Close()
			go http.Serve(mine, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "mine") }))
			_, port, _ := net.SplitHostPort(mine.Addr().String())
			get := func(url string) string {
				t.Helper()
				client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
				r, err := client.Get(url)
				if err != nil {
					t.Fatal(err)
				}
				defer r.Body.Close()
				body, _ := io.ReadAll(r.Body)
				return string(body)
			}
			c := f.working(t, sample, "--port", port)
			app := regexp.MustCompile(`App (http://127\.0\.0\.1:[0-9]+/)`).FindStringSubmatch(c.String())
			if app == nil || strings.HasSuffix(app[1], ":"+port+"/") || !strings.Contains(c.String(), "in use on the Mac") || !strings.Contains(f.get("calls"), "app.sock 127.0.0.1:"+port+"\n") {
				t.Fatal(c)
			}
			if get(app[1]) != "ready" || get("http://"+mine.Addr().String()+"/") != "mine" {
				t.Fatal("wrong program behind the port")
			}
			c.press(t, "\x03")
			c.expect(t, "[y/N] ")
			c.press(t, "\n")
			c.end(t)
		})
	}
}

func TestVMStops(t *testing.T) {
	for _, test := range []struct {
		name, log, want string
		starting        bool // before the editor answers
	}{
		{name: "editor ended", log: "clonejail: the editor ended\n", want: "✗ the editor ended on its own\r\n"},
		{name: "bridge.js failed", log: "Error: boom\x1b[2J\n    at x\n", want: "✗ the VM stopped on its own\r\nvm │ Error: boom[2J\r\nvm │     at x\r\n"},
		{name: "part of the line", log: "Error: clonejail: the editor ended\n", want: "✗ the VM stopped on its own\r\nvm │ Error: clonejail: the editor ended\r\n"},
		{name: "no log", want: "✗ the VM stopped on its own\r\n"},
		{name: "during the start", log: "Error: boom\n", want: "✗ the VM stopped on its own\r\nvm │ Error: boom\r\n", starting: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := setup(t, "")
			t.Setenv("NO_COLOR", "1")
			port := freePort(t)
			var c *console
			if test.starting {
				c = f.console(t, sample, "--port", port)
				f.wait(t, "token")
			} else {
				c = f.working(t, sample, "--port", port)
			}
			s := f.current(sample)
			write(f.dir+"/vm-log", test.log)
			write(f.dir+"/stopped", "yes")
			stopped := time.Now()
			if status := c.end(t); status != 1 || !strings.HasSuffix(c.String(), test.want) || strings.Contains(c.String(), "[y/N]") {
				t.Fatal(status, c)
			}
			if took := time.Since(stopped); took > 20*time.Second {
				t.Errorf("noticed only after %s", took)
			}
			if conn, err := net.Dial("tcp4", "127.0.0.1:"+port); err == nil {
				conn.Close()
				t.Error("port still open")
			}
			f.left(t, "work")
			f.status(t, s, saved)
		})
	}
}

// It checks the colours and the empty lines around the messages, and that NO_COLOR gives the same text without colours.
func TestMessages(t *testing.T) {
	for _, test := range []struct{ name, noColor, answer, last string }{
		{"code saved", "", "\n", "{green}✓ Code saved. Open it again with: {cyan}clonejail open NAME{reset}{reset}\n"},
		{"code deleted", "", "y\n", "{green}✓ Code deleted{reset}\n"},
		{"NO_COLOR", "1", "\n", "{green}✓ Code saved. Open it again with: {cyan}clonejail open NAME{reset}{reset}\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := setup(t, "")
			t.Setenv("NO_COLOR", test.noColor)
			port := freePort(t)
			c := f.working(t, sample, "--port", port)
			s := f.current(sample)
			c.press(t, "\x03")
			c.expect(t, "[y/N] ")
			c.press(t, test.answer)
			if status := c.end(t); status != 0 {
				t.Fatal(status, c)
			}
			text := strings.ReplaceAll(c.String(), "\r\n", "\n")
			web := regexp.MustCompile(`http://127\.0\.0\.1:[0-9]+/\?tkn=`).FindString(text) + f.get("token")
			colours := []string{"{bold}", bold, "{cyan}", cyan, "{green}", green, "{reset}", reset}
			if test.noColor != "" {
				for i := 1; i < len(colours); i += 2 {
					colours[i] = ""
				}
			}
			words := strings.NewReplacer(append(colours, "NAME", s.title(), "VM_ID", s.name("vm"), "WEB", web, "PORT", port)...)
			for _, want := range []string{
				"{bold}Session NAME, VM VM_ID{reset}\n",
				"\n\n{bold}{cyan}Editor WEB{reset}\n{bold}{cyan}App http://127.0.0.1:PORT/{reset}\n" +
					"{bold}Ctrl+C deletes the VM and asks about the code. Save open files first.{reset}\n\n",
				// The terminal writes ^C without the end of the line.
				"\n{green}✓ VM deleted{reset}\n{bold}Delete the code too? [y/N] {reset}",
				test.last,
			} {
				if want = words.Replace(want); !strings.Contains(text, want) {
					t.Errorf("no %q in %q", want, text)
				}
			}
		})
	}
	// The terminal writes ^C also while the VM is being removed.
	t.Run("second Ctrl+C", func(t *testing.T) {
		f := setup(t, "hang-probe")
		t.Setenv("NO_COLOR", "1")
		c := f.console(t, sample, "--port", freePort(t))
		f.wait(t, "waiting")
		c.press(t, "\x03")
		f.wait(t, "removing")
		c.press(t, "\x03")
		c.end(t)
		text := strings.ReplaceAll(c.String(), "\r\n", "\n")
		if strings.Count(text, "^C") != 2 || !strings.Contains(text, "\n✓ VM deleted\n✓ Code saved.") {
			t.Errorf("want two ^C and the result in a line of its own: %q", text)
		}
	})
}

// It checks the lists above the questions, and that NO_COLOR gives the same text without colours.
func TestRemovalList(t *testing.T) {
	const (
		incompleteRow  = "  {cyan}HALF{reset}PAD_ONE  {yellow}incomplete{reset}   https://example.com/o/half         {red}everything{reset}\n"
		interruptedRow = "  {cyan}LEFT{reset}PAD_TWO  {yellow}interrupted{reset}  https://example.com/o/left-longer  "
		sessions       = "{bold}{yellow}Sessions (2){reset}\n  {dim}NAME{reset}NAMEPAD  {dim}STATE{reset}        {dim}URL{reset}                                {dim}REMOVES{reset}\n"
		images         = "{bold}{yellow}Old images (1){reset}\n  {dim}NAME{reset}                    {dim}BUILT{reset}             {dim}PACKED{reset}\n" +
			"  {cyan}" + oldTag + "{reset}  2026-01-02 09:00  687 MB\n\n" +
			"  All images of Apple container use {bold}{white}28.6 GB{reset}, unpacked copies included.\n\n"
	)
	for _, test := range []struct {
		name, noColor, command string
		sessions, image        bool
		want                   string
	}{
		{"clean", "", "clean", true, true, sessions + "ROWS" + "\n" + images +
			"{bold}Remove 1 old image and the leftovers of 2 sessions? Saved code is kept. [y/N] {reset}"},
		{"NO_COLOR", "1", "clean", true, true, sessions + "ROWS" + "\n" + images +
			"{bold}Remove 1 old image and the leftovers of 2 sessions? Saved code is kept. [y/N] {reset}"},
		{"only sessions", "", "clean", true, false, sessions + "ROWS" + "\n" +
			"{bold}Remove the leftovers of 2 sessions? Saved code is kept. [y/N] {reset}"},
		{"only images", "", "clean", false, true, images + "{bold}Remove 1 old image? Saved code is kept. [y/N] {reset}"},
		{"all images", "", "clean --all", false, true, "{bold}{yellow}Old images (1){reset}\n  {dim}NAME{reset}                    {dim}BUILT{reset}             {dim}PACKED{reset}\n" +
			"  {cyan}" + oldTag + "{reset}  2026-01-02 09:00  687 MB\n\n" +
			"{bold}{yellow}Images that clean keeps without --all (1){reset}\n  {dim}NAME{reset}                    {dim}BUILT{reset}             {dim}PACKED{reset}  {dim}KEPT BECAUSE{reset}\n" +
			"  {yellow}" + imageTag() + "{reset}  {yellow}2026-01-10 09:00{reset}  {yellow}687 MB{reset}  {yellow}current image{reset}\n\n" +
			"  All images of Apple container use {bold}{white}28.6 GB{reset}, unpacked copies included.\n\n" +
			"{yellow}!{reset} Without the current image, open and new sessions need a new build and your consent to the license.\n\n" +
			"{bold}Remove 2 images of clonejail? Saved code is kept. [y/N] {reset}"},
		{"purge", "", "purge --all", true, false, sessions + "ROWS" + "\n" +
			"{bold}Delete all listed sessions (2) with their code? [y/N] {reset}"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := setup(t, "")
			t.Setenv("TZ", "Asia/Tokyo")
			t.Setenv("NO_COLOR", test.noColor)
			var rows, half, left, pad, padHalf, padLeft string
			if test.sessions {
				a := f.seed(t, "https://example.com/o/half", "C", "work").title()
				b := f.seed(t, "https://example.com/o/left-longer", "R", "work", "vm").title()
				width := max(len(a), len(b))
				half, left = a, b
				padHalf, padLeft = strings.Repeat(" ", width-len(a)), strings.Repeat(" ", width-len(b))
				pad = strings.Repeat(" ", width-len("NAME"))
				removes := "VM, the code is kept\n"
				if test.command != "clean" {
					removes = "{red}everything{reset}\n"
				}
				rows = incompleteRow + interruptedRow + removes
			}
			if test.image {
				f.image(oldTag, oldDate)
			}
			colours := []string{"{bold}", bold, "{dim}", dim, "{white}", white, "{cyan}", cyan, "{red}", red, "{yellow}", yellow, "{reset}", reset}
			if test.noColor != "" {
				for i := 1; i < len(colours); i += 2 {
					colours[i] = ""
				}
			}
			want := strings.NewReplacer("ROWS", rows, "NAMEPAD", pad).Replace(test.want)
			want = strings.NewReplacer("PAD_ONE", padHalf, "PAD_TWO", padLeft).Replace(want)
			want = strings.NewReplacer(append(colours, "HALF", half, "LEFT", left)...).Replace(want)
			status, out := f.answer(t, "n\n", strings.Fields(test.command)...)
			if out = strings.ReplaceAll(out, "\r\n", "\n"); status != 0 || !strings.HasPrefix(out, want) {
				t.Errorf("status %d\nwant %q\ngot  %q", status, want, out)
			}
		})
	}
}

func TestLogOfSession(t *testing.T) {
	f := setup(t, "logs")
	t.Setenv("CJ_LOG", "Delete the code too? [y/N]")
	c := f.working(t, sample, "--port", freePort(t))
	c.expect(t, "The log of the editor ended")
	c.press(t, "\x03")
	c.expect(t, "Delete the code too? [y/N] ")
	// The end of the log must not end the session, so the real question comes after Ctrl+C.
	c.press(t, "\n")
	if status := c.end(t); status != 0 {
		t.Fatal(status, c)
	}
	text := c.String()
	if !strings.Contains(text, vmPrefix+"VM says Delete") || !strings.Contains(text, "token <token>") || strings.Count(text, f.get("token")) != 1 {
		t.Fatal("log without prefix or with the token", text)
	}
}

// The line only informs, so a problem with it does not change the status.
func TestDoctorImages(t *testing.T) {
	real := macOS
	t.Cleanup(func() { macOS = real })
	macOS = func() (string, error) { return "27.0", nil }
	const space = " All images of Apple container use 28.6 GB\n"
	for _, test := range []struct{ name, fault, want string }{
		{"no old image", "", "  ✓ Images           1 of clonejail." + space + "\n"},
		{"old image", "", "  ✓ Images           2 of clonejail, 1 old." + space + "      Remove old images with: clonejail clean\n"},
		{"no space", "df-fail", "  ! Images           2 of clonejail, 1 old\n      Cannot check the space of the images: exit status 1\n      Remove old images with: clonejail clean\n"},
		{"no list", "images-fail", "  ! Images           Cannot check the images: cannot list images: exit status 1\n"},
		{"active session without VM", "", "  ! Images           2 of clonejail." + space + "      Old images were not checked: "},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := setup(t, test.fault)
			if test.name != "no old image" {
				f.image(oldTag, oldDate)
				f.putImage(fakeImage{fakeRepository + "clonejail-other:1", "sha256:other", oldDate, "", oldDate})
			}
			if test.name == "active session without VM" {
				f.occupy(t, f.seed(t, sample, "R", "work"))
			}
			if status, out, msg := run("doctor"); status != 0 || !strings.Contains(out, "\n"+test.want) || !strings.Contains(out, "clonejail is ready.") {
				t.Fatal(status, out, msg)
			}
			if calls := f.get("calls"); strings.Contains(calls, "delete") || strings.Contains(calls, "system start") {
				t.Fatal(calls)
			}
		})
	}
}

func TestDoctor(t *testing.T) {
	real := macOS
	t.Cleanup(func() { macOS = real })
	macOS = func() (string, error) { return "27.0", nil }
	changes := regexp.MustCompile(`(?m)^(run|build|builder|stop|delete|exec|volume (create|delete)|system start)\b`)
	for _, test := range []struct {
		fault, want string
		status      int
	}{{"", "✓ Image            clonejail:", 0}, {"off", "container system start", 1}, {"absent", "clonejail update", 1}, {"no command", "not installed", 1}, {"old macOS", "macOS 26", 1}} {
		t.Run(test.fault, func(t *testing.T) {
			f := setup(t, test.fault)
			lost := f.seed(t, sample, "-", "work", "vm")
			left := f.seed(t, "https://example.com/o/left", "R", "work", "vm")
			if test.fault == "no command" {
				f.forget("container")
			}
			if err := os.MkdirAll(f.dir+"/home/Applications/Firefox Developer Edition.app", 0o700); err != nil {
				t.Fatal(err)
			}
			if test.fault == "old macOS" {
				macOS = func() (string, error) { return "15.7", nil }
				defer func() { macOS = func() (string, error) { return "27.0", nil } }()
			}
			status, out, msg := run("doctor")
			if status != test.status || !strings.Contains(out, test.want) {
				t.Fatal(status, out, msg)
			}
			if !regexp.MustCompile(`(?m)^  [✓!] Browsers         .*\bfirefox-dev$`).MatchString(out) {
				t.Error("browser not listed", out)
			}
			// The last line gives the answer, and it must agree with the status and the signs.
			answer := "\n\nclonejail is ready.\n"
			if test.status != 0 {
				answer = "\n\nclonejail is not ready. Fix the lines with ✗ first.\n"
			}
			if !strings.HasPrefix(out, "Setup\n") || !strings.HasSuffix(out, answer) || strings.Contains(strings.TrimSuffix(out, answer), "✗") != (test.status != 0) {
				t.Error("wrong answer", out)
			}
			if calls := f.get("calls"); changes.MatchString(calls) || test.fault == "" && calls == "" {
				t.Fatal(calls)
			}
			f.left(t, "work", "vm")
			if test.fault == "" {
				vm, volume := strings.Index(out, "container delete --force "+lost.name("vm")), strings.Index(out, "container volume delete "+lost.name("work"))
				if vm < 0 || volume < vm || strings.Contains(out, left.name("work")) || !regexp.MustCompile(`(?m)^  ! `+left.title()+` +interrupted\n      Remove the leftovers with: clonejail clean$`).MatchString(out) {
					t.Fatal(out)
				}
			}
		})
	}
	t.Run("space in the path", func(t *testing.T) {
		f := setup(t, "")
		s := f.seed(t, sample, "X", "work")
		home := f.dir + "/it's my home"
		if err := os.Symlink(f.dir+"/home", home); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HOME", home)
		_, out, _ := run("doctor")
		line := regexp.MustCompile(`(?m)^ +(rm .*)$`).FindStringSubmatch(out)
		if line == nil {
			t.Fatal("no command", out)
		}
		if text, err := exec.Command("/bin/sh", "-c", "PATH=/bin; "+line[1]).CombinedOutput(); err != nil {
			t.Fatalf("%s: %s", line[1], text)
		}
		if _, err := os.Stat(s.file()); !os.IsNotExist(err) {
			t.Fatal("the command did not remove the file", line[1])
		}
	})
	t.Run("changes nothing at first use", func(t *testing.T) {
		f := setup(t, "")
		if status, out, _ := run("doctor"); status != 0 {
			t.Fatal(out)
		}
		if status, out, _ := run("list"); status != 0 || out != "No sessions.\n" {
			t.Fatal(out)
		}
		if _, err := os.Stat(f.dir + "/home/.local"); !os.IsNotExist(err) {
			t.Fatal("created the state directory")
		}
	})
}

func TestTitle(t *testing.T) {
	owner := strings.Repeat("a", 26)
	for url, want := range map[string]string{
		"https://github.com/octocat/Hello-World":         "hello-world-aaaa",
		"https://github.com/octocat/Hello-World/pull/42": "hello-world-pr-42-aaaa",
		"https://example.com/octocat/Hello-World/pull/4": "4-aaaa",
		"https://gitlab.com/a/b/x/-/merge_requests/42":   "x-mr-42-aaaa",
		"https://codeberg.org/o/x/pulls/42":              "x-pr-42-aaaa",
		"https://gitlab.com/a/b/pulls/2048":              "2048-aaaa", // the name in 0.5, so that a saved session opens
		"https://example.com/o/My_App.v2.git/":           "my-app-v2-aaaa",
		"https://example.com/o/___":                      "repo-aaaa",
		"https://example.com/" + strings.Repeat("x", 90): strings.Repeat("x", 40) + "-aaaa",
	} {
		got := session{owner: owner, url: url}.title()
		if got != want || !validName.MatchString(got) {
			t.Errorf("%s: %s, want %s", url, got, want)
		}
	}
	if !slices.Equal(ownName.FindStringSubmatch("clonejail-" + owner + "-vm")[1:], []string{owner, "vm"}) {
		t.Error("own name not recognised")
	}
}
