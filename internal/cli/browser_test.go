package cli

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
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
			if strings.Contains(calls, token) || strings.Contains(link, "?tkn=") || !strings.Contains(calls, "app.sock 127.0.0.1:"+port+"\n") {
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
	t.Run("does not return", func(t *testing.T) {
		f := setup(t, "hang-browser")
		c := f.working(t, sample, "--browser", "firefox", "--port", port)
		c.expect(t, "Cannot open Firefox")
		f.watched(t)
		f.opened(t) // no second attempt
		f.status(t, f.current(sample), active)
		f.keep(t, c)
	})
	t.Run("Ctrl+C while it starts", func(t *testing.T) {
		f := setup(t, "hang-open")
		c := f.console(t, sample, "--port", port)
		f.editor(t)
		f.wait(t, "waiting")
		f.keep(t, c)
		if out := c.String(); strings.Contains(out, "Cannot open") {
			t.Error("the stopped session blames the browser", out)
		}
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

// Without --browser the variable decides, then macOS. Each result is one of the supported browsers in a private window.
func TestDefaultBrowser(t *testing.T) {
	const chrome, firefox = "-na Google Chrome --args --incognito --new-window", "-na Firefox --args -private-window"
	for _, test := range []struct {
		name, variable, system string
		args                   []string
		want, message          string
		asked                  bool
	}{
		{"macOS", "", "/Applications/Firefox.app", nil, firefox, "", true},
		{"macOS in another directory", "", "/Users/x/Applications/Google Chrome Beta.app", nil, "-na Google Chrome Beta --args --incognito --new-window", "", true},
		{"unsupported", "", "/System/Applications/Safari.app", nil, chrome, "Safari is not supported, so clonejail uses Google Chrome.", true},
		{"unknown", "", "", nil, chrome, "The default browser of macOS is unknown, so clonejail uses Google Chrome.", true},
		{"variable", "firefox", "/Applications/Google Chrome.app", nil, firefox, "", false},
		{"option", "firefox", "/Applications/Firefox.app", []string{"--browser", "chrome"}, chrome, "", false},
		{"option and a wrong variable", "safari", "/Applications/Firefox.app", []string{"--browser", "chrome"}, chrome, "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := setup(t, "")
			t.Setenv(browserVariable, test.variable)
			t.Setenv("CJ_DEFAULT_BROWSER", test.system)
			c := f.working(t, append([]string{sample, "--port", freePort(t)}, test.args...)...)
			if got := f.opened(t); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
			out := c.String()
			if !strings.Contains(out, test.message) || test.message == "" && strings.Contains(out, "so clonejail uses") {
				t.Errorf("want the message %q in %s", test.message, out)
			}
			if (f.get("asked") != "") != test.asked {
				t.Errorf("macOS asked: %q", f.get("asked"))
			}
			f.keep(t, c)
		})
	}
	t.Run("unsupported and no Chrome", func(t *testing.T) {
		f := setup(t, "no-browser")
		t.Setenv("CJ_DEFAULT_BROWSER", "/System/Applications/Safari.app")
		c := f.working(t, sample, "--port", freePort(t))
		c.expect(t, "Cannot open Google Chrome")
		if out := c.String(); !strings.Contains(out, "Safari is not supported") || strings.Contains(out, "opens in") {
			t.Error("the first message promises what the second one denies", out)
		}
		f.keep(t, c)
	})
	t.Run("none", func(t *testing.T) {
		f := setup(t, "")
		t.Setenv(browserVariable, "none")
		c := f.console(t, sample, "--port", freePort(t))
		f.editor(t)
		c.expect(t, "Ctrl+C deletes the VM")
		f.watched(t)
		if f.get("opened") != "" || f.get("asked") != "" {
			t.Error("opened a browser", f.get("calls"))
		}
		f.keep(t, c)
	})
	t.Run("Ctrl+C during the question to macOS", func(t *testing.T) {
		f := setup(t, "")
		t.Setenv("CJ_DEFAULT_BROWSER", "hang")
		c := f.console(t, sample, "--port", freePort(t))
		f.editor(t)
		f.wait(t, "asked")
		f.keep(t, c)
		if out := c.String(); f.get("opened") != "" || strings.Contains(out, "so clonejail uses") || strings.Contains(out, "Cannot open") {
			t.Error("the stopped session still chose a browser", out)
		}
	})
	t.Run("wrong variable", func(t *testing.T) {
		f := setup(t, "not-running") // an accepted value fails at once instead of starting a session
		t.Setenv(browserVariable, "Firefox")
		for _, args := range [][]string{{sample}, {"open", "x"}, {"reopen", "x"}} {
			if status, _, msg := run(args...); status != 2 || !strings.Contains(msg, `Invalid browser in CLONEJAIL_BROWSER: "Firefox"`) {
				t.Errorf("%q: status %d, %s", args, status, msg)
			}
		}
		if calls := f.get("calls"); calls != "" {
			t.Error("engine called", calls)
		}
		if status, _, msg := run("list"); status != 1 || !strings.Contains(msg, "container system start") {
			t.Error("list does not open a browser, so it must reach the engine", status, msg)
		}
	})
}

// The address of the redirect is visible in the process list, so its port must not stay open without a browser.
func TestRedirectLimit(t *testing.T) {
	f := setup(t, "idle-browser")
	c := f.working(t, sample, "--port", freePort(t))
	link, err := url.Parse(f.get("opened"))
	if err != nil {
		t.Fatal(err)
	}
	// A request would close the port too, so the test only connects.
	reached := func() bool {
		conn, err := net.DialTimeout("tcp4", link.Host, time.Second)
		if err == nil {
			conn.Close()
		}
		return err == nil
	}
	if !reached() {
		t.Fatal("no redirect before the limit", c)
	}
	for deadline := time.Now().Add(10 * time.Second); reached(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the redirect is still open after the limit", c)
		}
	}
	f.watched(t)
	f.status(t, f.current(sample), active)
	f.keep(t, c)
}

func TestSystemBrowserLimit(t *testing.T) {
	f := setup(t, "")
	t.Setenv("CJ_DEFAULT_BROWSER", "hang")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	b, app, ok := systemBrowser(ctx)
	if ctx.Err() != nil || f.get("asked") == "" || b.name != "chrome" || app != "" || ok {
		t.Errorf("browser %q, application %q, supported %v, asked %q, test limit: %v", b.name, app, ok, f.get("asked"), ctx.Err())
	}
}

func TestDoctorBrowser(t *testing.T) {
	real := macOS
	t.Cleanup(func() { macOS = real })
	macOS = func() (string, error) { return "27.0", nil }
	const developer = "/Applications/Firefox Developer Edition.app"
	for _, test := range []struct {
		variable, system, want string
		status                 int
	}{
		{"", developer, `  ✓ Browsers         (.*, )?firefox-dev \(macOS default\)\n`, 0},
		// macOS knows applications in every directory.
		{"", "/Volumes/x/Firefox Developer Edition.app", `  ✓ Browsers         (.*, )?firefox-dev \(macOS default\)\n`, 0},
		{"firefox-dev", "/Applications/Safari.app", `  ✓ Browsers         (.*, )?firefox-dev \(CLONEJAIL_BROWSER\)\n`, 0},
		{"none", developer, `  ✓ Browsers         (.*, )?firefox-dev, none \(CLONEJAIL_BROWSER\)\n`, 0},
		{"", "/Applications/Safari.app", `because Safari is not supported\)`, 0},
		{"", "", `because the macOS default is unknown\)`, 0},
		{"safari", developer, `  ✗ Browsers         (.*, )?firefox-dev\n      CLONEJAIL_BROWSER is not valid: "safari"\n      Use one of: chrome, `, 1},
	} {
		f := setup(t, "")
		t.Setenv(browserVariable, test.variable)
		t.Setenv("CJ_DEFAULT_BROWSER", test.system)
		if !strings.HasPrefix(test.system, "/Volumes/") {
			if err := os.MkdirAll(f.dir+"/home"+developer, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if status, out, _ := run("doctor"); status != test.status || !regexp.MustCompile(test.want).MatchString(out) {
			t.Errorf("%q, %q: status %d, want %s in\n%s", test.variable, test.system, status, test.want, out)
		}
	}
	// macOS can still open it from another directory, so doctor must not call it missing.
	t.Run("in another directory", func(t *testing.T) {
		if _, err := os.Stat(developer); err == nil {
			t.Skip("Firefox Developer Edition is in /Applications")
		}
		setup(t, "")
		t.Setenv(browserVariable, "firefox-dev")
		const want = "Firefox Developer Edition was not found in /Applications or ~/Applications, but it would be used (CLONEJAIL_BROWSER)."
		if status, out, _ := run("doctor"); status != 0 || !strings.Contains(out, want) || strings.Contains(out, "not installed") {
			t.Errorf("status %d, want %q in\n%s", status, want, out)
		}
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
	words := strings.Fields(strings.ReplaceAll(line, ",", " "))
	if got := strings.Join(words, " "); got != browserNames() {
		t.Errorf("the help offers %q, want %q", got, browserNames())
	}
	if list := "    " + strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1] + ","; !strings.Contains(helps["open"], list) {
		t.Errorf("the help of open does not offer %q", list)
	}
}
