package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// opened returns the arguments of the only call of the browser launcher, without the address.
func (f fixture) opened(t *testing.T) string {
	t.Helper()
	var found []string
	for _, call := range strings.Split(f.get("calls"), "\n") {
		if strings.HasPrefix(call, "-") {
			found = append(found, call)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one call of the launcher, got %q", found)
	}
	call, ok := strings.CutSuffix(found[0], " "+f.get("opened"))
	if !ok {
		t.Fatalf("no address in %q", found[0])
	}
	return call
}

func TestBrowser(t *testing.T) {
	port := freePort(t)
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{"default", []string{sample, "--port", port}, "-na Google Chrome --args --incognito --new-window"},
		{"chrome", []string{sample, "--browser", "chrome", "--port", port}, "-na Google Chrome --args --incognito --new-window"},
		{"chrome-beta", []string{"--port", port, sample, "--browser", "chrome-beta"}, "-na Google Chrome Beta --args --incognito --new-window"},
		{"firefox", []string{"--browser", "firefox", "--port", port, sample}, "-na Firefox --args -private-window"},
		{"firefox-dev", []string{sample, "--port", port, "--browser", "firefox-dev"}, "-na Firefox Developer Edition --args -private-window"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := setup(t, "")
			c := f.working(t, test.args...)
			if got := f.opened(t); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
			link, token, calls := f.get("opened"), f.get("token"), f.get("calls")
			if strings.Contains(calls, token) || strings.Contains(link, "?tkn=") || !strings.Contains(calls, "start.sh repo "+port+"\n") {
				t.Error("token in arguments or wrong port", calls)
			}
			client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			r, err := client.Get(link)
			if err != nil {
				t.Fatal(err)
			}
			r.Body.Close()
			if r.StatusCode != 302 || !strings.HasSuffix(r.Header.Get("Location"), "?tkn="+token) {
				t.Error("no redirect to the editor", r.Status)
			}
			if r, err := client.Get(link); err == nil {
				r.Body.Close()
				if r.StatusCode == 302 {
					t.Error("link worked twice")
				}
			}
			f.keep(t, c)
		})
	}
	t.Run("none", func(t *testing.T) {
		f := setup(t, "")
		c := f.console(t, sample, "--browser", "none", "--port", port)
		_, token := f.editor(t)
		c.expect(t, "?tkn="+token)
		c.expect(t, "Ctrl+C deletes the VM")
		f.watched(t)
		if f.get("opened") != "" || strings.Contains(f.get("calls"), "-na ") {
			t.Error("opened a browser", f.get("calls"))
		}
		f.keep(t, c)
	})
	t.Run("unavailable", func(t *testing.T) {
		f := setup(t, "no-browser")
		c := f.working(t, sample, "--browser", "firefox-dev", "--port", port)
		c.expect(t, "Cannot open Firefox Developer Edition")
		f.watched(t)
		f.opened(t) // no second attempt with another browser
		f.status(t, f.current(sample), active)
		f.keep(t, c)
	})
	// TestOpen starts with a volume that exists. Only a new session writes the labels of the volume, where a choice could be saved.
	t.Run("not saved", func(t *testing.T) {
		f := setup(t, "")
		f.keep(t, f.working(t, sample, "--browser", "firefox", "--port", port))
		if got := f.opened(t); !strings.HasPrefix(got, "-na Firefox ") {
			t.Fatal(got)
		}
		f.forget("calls")
		c := f.working(t, "reopen", f.current(sample).title())
		if got := f.opened(t); !strings.HasPrefix(got, "-na Google Chrome ") {
			t.Error(got)
		}
		f.keep(t, c)
	})
}

// watched waits for the next check of the VM. It comes after the step that opens a browser, so a test does not look too early.
// The start of the VM asks for the same list, so call it only after the output of the session shows that the VM has started.
func (f fixture) watched(t *testing.T) {
	t.Helper()
	const check = "list --all --format json\n"
	before := strings.Count(f.get("calls"), check)
	for deadline := time.Now().Add(20 * time.Second); strings.Count(f.get("calls"), check) == before; time.Sleep(15 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the session does not watch the VM", f.get("calls"))
		}
	}
}

// keep ends a session in use and expects the saved code.
func (f fixture) keep(t *testing.T, c *console) {
	t.Helper()
	s := f.current(sample)
	c.press(t, "\x03")
	c.expect(t, "[y/N] ")
	c.press(t, "\n")
	if status := c.end(t); status != 0 {
		t.Fatal(status, c)
	}
	f.status(t, s, saved)
}

func TestInstalledBrowsers(t *testing.T) {
	home := t.TempDir()
	for _, b := range browsers {
		if b.app == "" {
			if b.installed(home) {
				t.Errorf("%s is no application", b.name)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Join(home, "Applications", b.app+".app"), 0o700); err != nil {
			t.Fatal(err)
		}
		if !b.installed(home) {
			t.Errorf("%s not found", b.name)
		}
	}
	if (browser{name: "x", app: "clonejail does not exist"}).installed(home) {
		t.Error("found a browser that does not exist")
	}
}

// The help repeats the names, so a new browser must not be missing there.
func TestBrowserNames(t *testing.T) {
	const names = "chrome chrome-beta firefox firefox-dev none"
	if browserNames() != names {
		t.Errorf("got %q, want %q", browserNames(), names)
	}
	_, line, _ := strings.Cut(usage, "--browser NAME")
	line, _, _ = strings.Cut(line, "\n")
	words := strings.Fields(strings.NewReplacer(",", " ", "(default)", " ", " or ", " ").Replace(line))
	if got := strings.Join(words, " "); got != browserNames() {
		t.Errorf("the help offers %q, want %q", got, browserNames())
	}
}
