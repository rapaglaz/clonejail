package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// browserVariable replaces the default browser of macOS for clonejail.
const browserVariable = "CLONEJAIL_BROWSER"

// browser opens the editor. Without an app only the link is printed. The zero value means that nothing was chosen.
type browser struct {
	name, app string
	private   []string // options for a private window, the address follows them
}

// The first one is used when the default browser of macOS is unknown or not in this list.
var browsers = []browser{
	{"chrome", "Google Chrome", []string{"--incognito", "--new-window"}},
	{"chrome-beta", "Google Chrome Beta", []string{"--incognito", "--new-window"}},
	{"firefox", "Firefox", []string{"-private-window"}},
	{"firefox-dev", "Firefox Developer Edition", []string{"-private-window"}},
	{name: "none"},
}

func browserNamed(name string) (browser, bool) {
	i := slices.IndexFunc(browsers, func(b browser) bool { return b.name == name })
	if i < 0 {
		return browser{}, false
	}
	return browsers[i], true
}

// systemBrowser returns the default browser of macOS. The system only selects one of the list, because clonejail must know
// the option for a private window. Otherwise the result is false, with the name of the application if it is known.
func systemBrowser(ctx context.Context) (b browser, app string, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	const script = `ObjC.import("AppKit"); $.NSWorkspace.sharedWorkspace.URLForApplicationToOpenURL($.NSURL.URLWithString("https://example.com")).path.js`
	cmd := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", script)
	// Ctrl+C must reach only clonejail. Otherwise the question can fail before the session knows that it ends.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	path, err := cmd.Output()
	app, isApp := strings.CutSuffix(filepath.Base(strings.TrimSpace(string(path))), ".app")
	if err != nil || !isApp {
		return browsers[0], "", false
	}
	if i := slices.IndexFunc(browsers, func(b browser) bool { return b.app == app }); i >= 0 {
		return browsers[i], app, true
	}
	return browsers[0], printable(app), false
}

// args are the arguments of the open command of macOS.
func (b browser) args(url string) []string {
	return slices.Concat([]string{"-na", b.app, "--args"}, b.private, []string{url})
}

func (b browser) installed(home string) bool {
	for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
		if _, err := os.Stat(filepath.Join(dir, b.app+".app")); b.app != "" && err == nil {
			return true
		}
	}
	return false
}
