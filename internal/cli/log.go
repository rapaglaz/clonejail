package cli

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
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

const (
	backlogLimit = 1000
	skippedLines = "%d lines of the log were skipped, because the terminal did not take them."
)

// backlog takes the output of a running VM at once and prints it in its own goroutine. Otherwise a stopped terminal, for
// example after Ctrl+S, would fill the pipe to the VM, and the editor hangs when it cannot write.
type backlog struct {
	out        *screen
	mu         sync.Mutex
	waiting    []output
	skipped    int
	ended, cut bool
	wake       chan struct{}
	done       chan struct{}
}

// output is a text and the number of log lines that are lost without it.
type output struct {
	text  string
	lines int
}

func newBacklog(out *screen) *backlog {
	b := &backlog{out: out, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go b.print()
	return b
}

// change also wakes up the goroutine that prints.
func (b *backlog) change(action func()) {
	b.mu.Lock()
	action()
	b.mu.Unlock()
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

// add takes a line of the log. The VM decides how many there are, so there is a limit.
func (b *backlog) add(line string) {
	b.change(func() {
		if len(b.waiting) < backlogLimit {
			b.waiting = append(b.waiting, output{line, 1})
		} else {
			b.skipped++
		}
	})
}

// Write takes a message of clonejail. There are only a few, so none is skipped.
func (b *backlog) Write(p []byte) (int, error) {
	b.change(func() {
		b.report()
		b.waiting = append(b.waiting, output{string(p), 0})
	})
	return len(p), nil
}

// report puts the message about the skipped lines after all that wait, because these lines came later. It needs the lock.
func (b *backlog) report() {
	if b.skipped > 0 {
		b.waiting = append(b.waiting, output{b.out.paint(yellow, "!") + " " + fmt.Sprintf(skippedLines, b.skipped) + "\n", b.skipped})
		b.skipped = 0
	}
}

// next returns an empty text when nothing waits.
func (b *backlog) next() (text string, end bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cut {
		return "", true
	}
	if len(b.waiting) == 0 {
		b.report()
	}
	if len(b.waiting) == 0 {
		return "", b.ended
	}
	text = b.waiting[0].text
	b.waiting = b.waiting[1:]
	return text, false
}

func (b *backlog) print() {
	defer close(b.done)
	for {
		text, end := b.next()
		switch {
		case end:
			return
		case text == "":
			<-b.wake
		default:
			io.WriteString(b.out, text)
		}
	}
}

// finish prints the rest at the end of a session and returns the number of lost log lines. A stopped terminal must not delay
// the removal of the VM, so there is a limit.
func (b *backlog) finish() (lost int) {
	b.change(func() { b.ended = true })
	select {
	case <-b.done:
	case <-time.After(time.Second):
	}
	b.change(func() {
		// Nothing may come after a question.
		b.cut = true
		lost = b.skipped
		for _, o := range b.waiting {
			lost += o.lines
		}
	})
	return lost
}

// close prints a last line that has no end.
func (l *vmLog) close() {
	if len(l.line) > 0 {
		l.flush()
	}
}
