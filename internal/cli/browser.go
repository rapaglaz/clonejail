package cli

import (
	"os"
	"path/filepath"
	"slices"
)

// browser opens the editor. Without an app, also as the zero value, only the link is printed.
type browser struct {
	name, app string
	private   []string // options for a private window, the address follows them
}

// The first one is the default.
var browsers = []browser{
	{"chrome", "Google Chrome", []string{"--incognito", "--new-window"}},
	{"chrome-beta", "Google Chrome Beta", []string{"--incognito", "--new-window"}},
	{"firefox", "Firefox", []string{"-private-window"}},
	{"firefox-dev", "Firefox Developer Edition", []string{"-private-window"}},
	{name: "none"},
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
