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
	"unicode/utf8"
	"unsafe"
)

const (
	red, yellow, green = "\x1b[31m", "\x1b[33m", "\x1b[32m"
	cyan, bold, dim    = "\x1b[36m", "\x1b[1m", "\x1b[2m"
	white              = "\x1b[97m" // the bright one, because the normal white is grey in many terminals
	reset              = "\x1b[0m"

	lineLimit = 1000
	vmPrefix  = "vm │ "
)

var (
	controls = regexp.MustCompile(`[^\t\n\p{L}\p{M}\p{N}\p{P}\p{S} ]`)
	failures = regexp.MustCompile(`(?i)\b(error|fatal|panic|fail|failed|failure)\b`)
	// fetch.sh writes CLONEJAIL_SKIPPED when the dependencies or submodules are missing.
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

// withoutSignal returns stderr under another descriptor. Go raises SIGPIPE on macOS only for a write to 1 or 2, and
// a warning that nobody reads must not stop a command. The write still returns an error.
func withoutSignal(stderr io.Writer) io.Writer {
	file, ok := stderr.(*os.File)
	if !ok {
		return stderr
	}
	fd, err := syscall.Dup(int(file.Fd()))
	if err != nil {
		return stderr // the messages are more important than the signal
	}
	syscall.CloseOnExec(fd)
	return os.NewFile(uintptr(fd), file.Name())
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

// cell is a part of a table. An empty colour leaves the text as it is.
type cell struct{ color, text string }

// table returns a list with a title and the number of its rows. The package tabwriter would count the colours as text.
func (o *screen) table(title string, head []string, rows [][]cell) string {
	var first []cell
	for _, name := range head {
		first = append(first, cell{dim, name})
	}
	lines := append([][]cell{first}, rows...)
	widths := make([]int, len(head))
	for _, line := range lines {
		for i, c := range line {
			widths[i] = max(widths[i], utf8.RuneCountInString(c.text))
		}
	}
	var text strings.Builder
	text.WriteString(o.paint(bold+yellow, fmt.Sprintf("%s (%d)", title, len(rows))) + "\n")
	for _, line := range lines {
		for i, c := range line {
			text.WriteString("  ")
			if c.color == "" {
				text.WriteString(c.text)
			} else {
				text.WriteString(o.paint(c.color, c.text))
			}
			if i < len(line)-1 {
				text.WriteString(strings.Repeat(" ", widths[i]-utf8.RuneCountInString(c.text)))
			}
		}
		text.WriteString("\n")
	}
	return text.String()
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
	line  []byte
	cut   bool
	// silent drops the lines of a log that nobody waits for any more. They could appear next to a question.
	silent atomic.Bool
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
	l.out.mu.Lock()
	defer l.out.mu.Unlock()
	// Under the lock, because the log can become silent while this line waits for it.
	if !l.silent.Load() {
		io.WriteString(l.out.w, line+"\n")
	}
}

// close prints a last line that has no end.
func (l *vmLog) close() {
	if len(l.line) > 0 {
		l.flush()
	}
}
