package cli

import (
	"fmt"
	"strings"
	"sync"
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

// slow is a terminal that takes nothing until it is opened.
type slow struct {
	open chan struct{}
	mu   sync.Mutex
	text strings.Builder
}

func (s *slow) Write(p []byte) (int, error) {
	<-s.open
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(p)
}

func (s *slow) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

func TestBacklog(t *testing.T) {
	const written = backlogLimit + 500
	fill := func(b *backlog) {
		log := vmLog{out: b.out, queue: b}
		for i := range written {
			fmt.Fprintf(&log, "line %d\n", i)
		}
	}
	t.Run("terminal continues", func(t *testing.T) {
		w := &slow{open: make(chan struct{})}
		b := newBacklog(newScreen(w))
		fill(b)
		close(w.open)
		if lost := b.finish(); lost != 0 {
			t.Fatal("lost lines:", lost)
		}
		var skipped int
		text := w.String()
		_, notice, _ := strings.Cut(text, "! ")
		fmt.Sscanf(notice, "%d lines of the log were skipped", &skipped)
		if printed := strings.Count(text, vmPrefix+"line "); skipped == 0 || printed < backlogLimit || printed+skipped != written {
			t.Fatalf("%d printed, %d skipped", printed, skipped)
		}
	})
	t.Run("terminal stays stopped", func(t *testing.T) {
		w := &slow{open: make(chan struct{})}
		b := newBacklog(newScreen(w))
		fill(b)
		started := time.Now()
		lost := b.finish()
		if waited := time.Since(started); waited > 5*time.Second {
			t.Fatal("the end of the session waited for the terminal", waited)
		}
		close(w.open)
		<-b.done
		// Only the line that was already on its way. The rest could come after a question.
		if printed := strings.Count(w.String(), "\n"); printed > 1 || printed+lost != written {
			t.Fatalf("%d lines after the end, %d lost", printed, lost)
		}
	})
}
