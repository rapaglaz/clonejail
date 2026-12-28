package cli

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestVMLog(t *testing.T) {
	const token = "SECRETTOKEN"
	for _, test := range []struct {
		name  string
		parts []string
		want  string
	}{
		{"prefix", []string{"Delete the code too? [y/N]\nEditor http://x\n"}, "vm │ Delete the code too? [y/N]\nvm │ Editor http://x\n"},
		{"split control sequence", []string{"a\x1b", "[2J\xc2", "\x9bb\r\n"}, "vm │ a[2Jb\n"},
		{"split letter", []string{"Zo\xc3", "\xa9\n"}, "vm │ Zoé\n"},
		{"token", []string{"tkn=SECRET", "TOKEN\n", "tkn=SECRET\x1bTOKEN\n"}, "vm │ tkn=<token>\nvm │ tkn=<token>\n"},
		{"no end", []string{"last"}, "vm │ last\n"},
		{"empty line", []string{"\n"}, "vm │ \n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out strings.Builder
			log := vmLog{out: newScreen(&out), token: token}
			for _, part := range test.parts {
				if n, err := log.Write([]byte(part)); n != len(part) || err != nil {
					t.Fatal(n, err)
				}
			}
			log.close()
			if out.String() != test.want {
				t.Fatalf("%q, want %q", out.String(), test.want)
			}
		})
	}
	t.Run("endless line", func(t *testing.T) {
		var out strings.Builder
		log := vmLog{out: newScreen(&out)}
		for range 1000 {
			log.Write([]byte(strings.Repeat("x", 4096)))
		}
		if len(log.line) > lineLimit || out.Len() != 0 {
			t.Fatal("line without a limit", len(log.line))
		}
		log.Write([]byte("\nnext\n"))
		if want := vmPrefix + strings.Repeat("x", lineLimit) + " …\n" + vmPrefix + "next\n"; out.String() != want {
			t.Fatalf("%q", out.String())
		}
	})
}

func TestScreen(t *testing.T) {
	var out strings.Builder
	o := &screen{w: &out, tty: true, color: true}
	log := vmLog{out: o}
	log.Write([]byte("npm error x\nnpm warn y\nplain\nCLONEJAIL_SKIPPED no package.json\nCLONEJAIL_SKIPPED the installation failed\n"))
	o.done("ready")
	o.result("Code %s", "deleted")
	// Without wrapping, the rest of a long line cannot start in the first column without the prefix.
	want := "\x1b[?7l" + red + "vm │ npm error x" + reset + "\x1b[?7h\n" +
		"\x1b[?7l" + yellow + "vm │ npm warn y" + reset + "\x1b[?7h\n" +
		"\x1b[?7lvm │ plain\x1b[?7h\n" +
		// Without its dependencies the code is not complete, and the line is easy to miss.
		"\x1b[?7l" + yellow + "vm │ CLONEJAIL_SKIPPED no package.json" + reset + "\x1b[?7h\n" +
		"\x1b[?7l" + red + "vm │ CLONEJAIL_SKIPPED the installation failed" + reset + "\x1b[?7h\n" +
		green + "✓" + reset + " ready\n" +
		green + "✓ Code deleted" + reset + "\n"
	if out.String() != want {
		t.Fatalf("wrapped or wrong colours: %q", out.String())
	}
	out.Reset()
	o.color = false // NO_COLOR
	log.Write([]byte("error\n"))
	if out.String() != "\x1b[?7lvm │ error\x1b[?7h\n" {
		t.Fatalf("%q", out.String())
	}
	if o := newScreen(&out); o.tty || o.color {
		t.Fatal("colours without a terminal")
	}
}

// stoppedScreen blocks the first write until the test continues it, like a terminal after Ctrl+S.
type stoppedScreen struct {
	text            strings.Builder
	blocked, resume chan struct{}
}

func (w *stoppedScreen) Write(p []byte) (int, error) {
	if w.text.Len() == 0 {
		close(w.blocked)
		<-w.resume
	}
	return w.text.Write(p)
}

// Lines that wait for a stopped terminal must not appear next to a question.
func TestSilentLog(t *testing.T) {
	w := &stoppedScreen{blocked: make(chan struct{}), resume: make(chan struct{})}
	o := &screen{w: w}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		log := &vmLog{out: o}
		cmd := exec.CommandContext(ctx, "/usr/bin/printf", `one\ntwo\nthree\n`)
		output, err := copyTo(cmd, log, log)
		if err != nil {
			t.Error(err)
			return
		}
		output.wait(ctx, cmd.Run(), false, log)
	}()
	<-w.blocked
	cancel()
	select {
	case <-returned:
	case <-time.After(10 * time.Second):
		close(w.resume)
		t.Fatal("waits for the stopped terminal")
	}
	close(w.resume)
	o.Write([]byte("question"))
	time.Sleep(200 * time.Millisecond) // a line after the question would need a moment
	o.mu.Lock()
	defer o.mu.Unlock()
	// The first line was already on its way.
	if got := w.text.String(); got != vmPrefix+"one\nquestion" {
		t.Fatalf("%q", got)
	}
}
