package cli

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	red, yellow, green = "\x1b[31m", "\x1b[33m", "\x1b[32m"
	cyan, bold         = "\x1b[36m", "\x1b[1m"
	reset              = "\x1b[0m"

	lineLimit = 1000
	vmPrefix  = "vm │ "
)

var (
	controls = regexp.MustCompile(`[^\t\n\p{L}\p{M}\p{N}\p{P}\p{S} ]`)
	failures = regexp.MustCompile(`(?i)\b(error|fatal|panic|fail|failed|failure)\b`)
	// fetch.sh writes CLONEJAIL_SKIPPED when the dependencies are missing.
	warnings = regexp.MustCompile(`(?i)\b(warn|warning|CLONEJAIL_SKIPPED)\b`)
)

func printable(text string) string {
	return controls.ReplaceAllString(strings.ToValidUTF8(text, ""), "")
}

// terminal filters the messages of the container command itself. Output of a VM goes through vmLog.
type terminal struct{ io.Writer }

func (w terminal) Write(p []byte) (int, error) {
	// An error here would make a successful command look failed, and a cleanup would stop with the VM still running.
	io.WriteString(w.Writer, printable(string(p)))
	return len(p), nil
}

// screen keeps lines whole, because the log of the VM and the messages of the program come at the same time.
type screen struct {
	mu         sync.Mutex
	w          io.Writer
	tty, color bool
}

func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	if !ok {
		return false
	}
	// The mode of the file is not enough: /dev/null is a character device too.
	var settings syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), syscall.TIOCGETA, uintptr(unsafe.Pointer(&settings)))
	return errno == 0
}

func newScreen(w io.Writer) *screen {
	tty := isTerminal(w)
	return &screen{w: w, tty: tty, color: tty && os.Getenv("NO_COLOR") == ""}
}

func (o *screen) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.w.Write(p)
}

func (o *screen) paint(color, text string) string {
	if !o.color {
		return text
	}
	return color + text + reset
}

func (o *screen) say(color, sign, format string, args ...any) {
	fmt.Fprintln(o, o.paint(color, sign), fmt.Sprintf(format, args...))
}

func (o *screen) done(format string, args ...any) { o.say(green, "✓", format, args...) }
func (o *screen) warn(format string, args ...any) { o.say(yellow, "!", format, args...) }
func (o *screen) fail(format string, args ...any) { o.say(red, "✗", format, args...) }

// result colours the whole line, so that the end of a session or of a removal stands out from the log of the VM.
func (o *screen) result(format string, args ...any) {
	fmt.Fprintln(o, o.paint(green, "✓ "+fmt.Sprintf(format, args...)))
}

// vmLog marks every line of a VM. Without the prefix code in the VM could imitate a question or a link of clonejail.
type vmLog struct {
	out   *screen
	token string
	copy  *strings.Builder // optional, for the answer of the probe
	queue *backlog         // optional, for a VM that must not wait for the terminal
	line  []byte
	cut   bool
}

func (l *vmLog) Write(p []byte) (int, error) {
	if l.copy != nil {
		l.copy.Write(p)
	}
	for _, b := range p {
		switch {
		case b == '\n':
			l.flush()
		case len(l.line) < lineLimit:
			l.line = append(l.line, b)
		default:
			l.cut = true
		}
	}
	return len(p), nil
}

func (l *vmLog) flush() {
	// First the filter, then the token: a control character inside the token would hide it from the search.
	text := printable(string(l.line))
	if l.token != "" {
		text = strings.ReplaceAll(text, l.token, "<token>")
	}
	if l.cut {
		text += " …"
	}
	l.line, l.cut = l.line[:0], false
	line := vmPrefix + text
	if failures.MatchString(text) {
		line = l.out.paint(red, line)
	} else if warnings.MatchString(text) {
		line = l.out.paint(yellow, line)
	}
	if l.out.tty {
		// A wrapped line would continue in the first column without the prefix, so wrapping is off for this line.
		line = "\x1b[?7l" + line + "\x1b[?7h"
	}
	if l.queue != nil {
		l.queue.add(line + "\n")
		return
	}
	io.WriteString(l.out, line+"\n")
}

const backlogLimit = 1000

// backlog takes the lines of the editor at once and prints them in its own goroutine. Otherwise a stopped terminal, for
// example after Ctrl+S, would fill the pipe to the VM, and the editor hangs when it cannot write.
type backlog struct {
	out               *screen
	lines             chan string
	skipped           atomic.Int64
	ending, cut, done chan struct{}
}

func newBacklog(out *screen) *backlog {
	b := &backlog{out: out, lines: make(chan string, backlogLimit), ending: make(chan struct{}), cut: make(chan struct{}), done: make(chan struct{})}
	go b.print()
	return b
}

func (b *backlog) add(line string) {
	select {
	case b.lines <- line:
	default:
		b.skipped.Add(1)
	}
}

func (b *backlog) print() {
	defer close(b.done)
	for {
		select {
		case <-b.cut:
			return
		default:
		}
		if len(b.lines) == 0 {
			// The skipped lines came after those that were printed until now.
			if n := b.skipped.Swap(0); n > 0 {
				b.out.warn("%d lines of the log were skipped, because the terminal did not take them.", n)
			}
			select {
			case <-b.ending:
				return
			default:
			}
		}
		select {
		case line := <-b.lines:
			io.WriteString(b.out, line)
		case <-b.ending:
		}
	}
}

// finish prints the rest. A stopped terminal must not delay the removal of the VM, so there is a limit.
func (b *backlog) finish() {
	close(b.ending)
	select {
	case <-b.done:
	case <-time.After(time.Second):
		close(b.cut)
	}
}

// close prints a last line that has no end.
func (l *vmLog) close() {
	if len(l.line) > 0 {
		l.flush()
	}
}
