package cli

import (
	"bytes"
	"strings"
	"testing"
)

func run(args ...string) (status int, stdout, stderr string) {
	var out, err bytes.Buffer
	status = Run(args, strings.NewReader("no\n"), &out, &err)
	return status, out.String(), err.String()
}

func TestHelp(t *testing.T) {
	for _, args := range [][]string{nil, {"-h"}, {"--help"}, {"--version", "--help"}} {
		if status, stdout, stderr := run(args...); status != 0 || stdout != usage || stderr != "" {
			t.Errorf("%q: status %d, stdout %q, stderr %q", args, status, stdout, stderr)
		}
	}
}

func TestCommandHelp(t *testing.T) {
	f := setup(t, "")
	kept := f.seed(t, sample, "R", "work")
	for command, words := range map[string][]string{
		"open": {"clonejail open <name>", "--port N", "1024 to 65535", "--browser NAME", browserVariable}, "purge": {"clonejail purge <name>", "--all"},
		"completion": {"bash", "zsh", "fish"}, "list": nil, "clean": {"--all", "current one"}, "update": nil, "doctor": nil, "images": {"built earlier", "built later"},
	} {
		status, text, stderr := run(command, "--help")
		if status != 0 || stderr != "" || text == usage || !strings.Contains(text, "\nUsage\n  clonejail "+command) {
			t.Errorf("%s: status %d, stdout %q, stderr %q", command, status, text, stderr)
		}
		for _, word := range words {
			if !strings.Contains(text, word) {
				t.Errorf("%s: no %q in %q", command, word, text)
			}
		}
		// The help wins over all other words, also over wrong ones.
		for _, args := range [][]string{
			{command, "-h"}, {"-h", command}, {"--help", command}, {command, kept.title(), "--help"}, {command, "--all", "x", "--help"},
			{"--port", "80", command, "--help"}, {command, "--browser", "--help"}, {"--no-install", command, "--help"}, {"--version", command, "--help"},
			{"--all", command, "--help"}, {"--port=3000", command, "--help"},
		} {
			if status, stdout, stderr := run(args...); status != 0 || stdout != text || stderr != "" {
				t.Errorf("%q: status %d, stdout %q, stderr %q", args, status, stdout, stderr)
			}
		}
	}
	for alias, command := range aliases {
		_, want, _ := run(command, "--help")
		if status, stdout, _ := run(alias, "--help"); status != 0 || stdout != want {
			t.Errorf("%s: status %d, stdout %q", alias, status, stdout)
		}
	}
	for _, args := range [][]string{{sample, "--help"}, {"--port", "3000", "-h"}, {"--help", "-h"}} {
		if status, stdout, _ := run(args...); status != 0 || stdout != usage {
			t.Errorf("%q: status %d, stdout %q", args, status, stdout)
		}
	}
	for _, args := range [][]string{{"udpate", "--help"}, {"--help", "udpate"}} {
		if status, stdout, stderr := run(args...); status != 2 || stdout != "" || !strings.Contains(stderr, `Unknown command or option: "udpate"`) {
			t.Errorf("%q: status %d, stdout %q, stderr %q", args, status, stdout, stderr)
		}
	}
	if calls := f.get("calls"); calls != "" || !f.has(kept, "work") {
		t.Error("the help started something:", calls)
	}
}

func TestHelpColors(t *testing.T) {
	f := setup(t, "")
	help := func(args ...string) string {
		c := f.console(t, append(args, "--help")...)
		if status := c.end(t); status != 0 {
			t.Fatal(status, c)
		}
		return strings.ReplaceAll(c.String(), "\r\n", "\n")
	}
	colored := help()
	for _, line := range []string{
		bold + "Sessions" + reset,
		"  " + cyan + "-h" + reset + ", " + cyan + "--help" + reset + "                Show this help, or after a command its parameters",
		bold + "Options for <https-url> and open" + reset,
		"  " + cyan + "clonejail" + reset + " " + cyan + "open" + reset + " " + bold + "<name>" + reset + "     Open a saved session in a new VM",
		"  " + cyan + "purge" + reset + " " + bold + "<name>" + reset + " | " + cyan + "--all" + reset + "      Delete one session or all of them with the code",
		"  " + cyan + "--port" + reset + " " + bold + "N" + reset + "                  Port of the application (new session: 4200)",
		"  " + cyan + "--no-install" + reset + "              Skip the dependencies, only for <https-url>",
		"  clonejail open my-project --port 3000",
		"Ctrl+C deletes the VM and asks about the code.",
	} {
		if !strings.Contains(colored, "\n"+line+"\n") {
			t.Errorf("no line %q in\n%s", line, colored)
		}
	}
	if plain := strings.NewReplacer(cyan, "", bold, "", reset, "").Replace(colored); plain != usage {
		t.Errorf("the colours change the text: %q", plain)
	}
	open := help("open")
	for _, line := range []string{
		bold + "Usage" + reset,
		"  " + cyan + "clonejail" + reset + " " + cyan + "open" + reset + " " + bold + "<name>" + reset + " [" + cyan + "--port" + reset + " " + bold + "N" + reset + "] [" + cyan + "--browser" + reset + " " + bold + "NAME" + reset + "]",
		"  clonejail open my-project --port 3000",
	} {
		if !strings.Contains(open, "\n"+line+"\n") {
			t.Errorf("no line %q in\n%s", line, open)
		}
	}
	if plain := strings.NewReplacer(cyan, "", bold, "", reset, "").Replace(open); plain != helps["open"] {
		t.Errorf("the colours change the text: %q", plain)
	}
	t.Setenv("NO_COLOR", "1")
	if plain := help(); plain != usage {
		t.Errorf("colours with NO_COLOR: %q", plain)
	}
}

func TestVersion(t *testing.T) {
	status, stdout, stderr := run("--version")
	if fields := strings.Fields(stdout); status != 0 || len(fields) != 2 || fields[0] != "clonejail" || stderr != "" {
		t.Errorf("status %d, stdout %q, stderr %q", status, stdout, stderr)
	}
}

func TestWrongArguments(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string // the part of the message that names the problem
	}{
		{[]string{"unknown"}, "Unknown command or option: \"unknown\"\n  clonejail --help\n"},
		// They are only options
		{[]string{"help"}, `Unknown command or option: "help"`},
		{[]string{"help", "open"}, `Unknown command or option: "help"`},
		{[]string{"help", "--help"}, `Unknown command or option: "help"`},
		{[]string{"version"}, `Unknown command or option: "version"`},
		{[]string{"--unknown"}, `Unknown command or option: "--unknown"`},
		{[]string{""}, `Unknown command or option: ""`},
		{[]string{"--unknown", "help"}, `Unknown command or option: "--unknown"`},
		{[]string{"--version", "x"}, `Unexpected argument: "x"`},
		{[]string{"\x1b[31m"}, `Unknown command or option: "\x1b[31m"`},
		{[]string{"open"}, `Missing name after: "open"`},
		{[]string{"open", ""}, `Invalid name: ""`},
		{[]string{"open", "../x"}, `Invalid name: "../x"`},
		{[]string{"clean", ""}, `Unexpected argument: ""`},
		{[]string{"clean", "x"}, "clonejail purge x"},
		{[]string{"clean", "--all", "x"}, `Unexpected argument: "x"`},
		{[]string{"clean", "x", "--all"}, `Unexpected argument: "x"`},
		{[]string{"clean", "--all", "--all"}, `Unexpected argument: "--all"`},
		{[]string{"clean", "--force"}, `Unexpected argument: "--force"`},
		{[]string{"clean", "--all", "--port", "3000"}, `Unexpected argument: "--port"`},
		{[]string{"purge"}, `Missing name or --all after: "purge"`},
		{[]string{"purge", ""}, `Invalid name: ""`},
		{[]string{"purge", "--force"}, `Invalid name: "--force"`},
		{[]string{"purge", "x", "--all"}, `Unexpected argument: "--all"`},
		{[]string{"purge", "--all", "x"}, `Unexpected argument: "x"`},
		{[]string{"open", "--all"}, `Invalid name: "--all"`},
		{[]string{"open", "x", "--port", "80"}, `Invalid port: "80"`},
		{[]string{"open", "x", "--port", "04200"}, `Invalid port: "04200"`},
		{[]string{"list", "x"}, `Unexpected argument: "x"`},
		{[]string{"purge", "x", "y"}, `Unexpected argument: "y"`},
		{[]string{"purge", "x", "--port", "4200"}, `Unexpected argument: "--port"`},
		{[]string{"open", "x", "--port"}, `Missing value after: "--port"`},
		{[]string{"open", "x", "--browser"}, `Missing value after: "--browser"`},
		{[]string{"open", "x", "--port", "3000", "--browser"}, `Missing value after: "--browser"`},
		{[]string{"open", "x", "--browser", "safari"}, `Invalid browser: "safari"`},
		{[]string{"reopen", "x", "--browser", ""}, `Invalid browser: ""`},
		{[]string{"open", "x", "--browser", "Firefox"}, `Invalid browser: "Firefox"`},
		{[]string{"open", "x", "--browser", "--port", "3000"}, `Invalid browser: "--port"`},
		{[]string{"open", "x", "--browser=firefox"}, `Unexpected argument: "--browser=firefox"`},
		{[]string{"open", "x", "--browser", "firefox", "--browser", "firefox"}, `Repeated option: "--browser"`},
		{[]string{"open", "x", "--port", "3000", "--browser", "none", "--port", "3000"}, `Repeated option: "--port"`},
		{[]string{"open", "x", "--browser", "firefox", "y"}, `Unexpected argument: "y"`},
		{[]string{"open", "--browser", "firefox"}, `Missing name after: "open"`},
		{[]string{"--browser", "firefox"}, `Missing URL or command after: "firefox"`},
		{[]string{"--browser", sample}, `Invalid browser: "https://example.com/o/x"`},
		{[]string{"--port", "3000", "open", "x", "--port", "3000"}, `Repeated option: "--port"`},
		{[]string{"--port", "3000", "open", "--browser", "none", "x", "y"}, `Unexpected argument: "y"`},
		{[]string{"--browser", "firefox", "list"}, `Unexpected argument: "--browser"`},
		{[]string{"--port", "3000", "purge", "x"}, `Unexpected argument: "--port"`},
		{[]string{"--browser", "none", "--version"}, `Unexpected argument: "--browser"`},
		{[]string{"purge", "x", "--browser", "firefox"}, `Unexpected argument: "--browser"`},
		{[]string{"list", "--browser", "firefox"}, `Unexpected argument: "--browser"`},
		{[]string{"open", "x", "--no-install"}, `Unexpected argument: "--no-install"`},
		{[]string{"--no-install", "reopen", "x", "--port", "3000"}, `Unexpected argument: "--no-install"`},
		{[]string{"--no-install", "list"}, `Unexpected argument: "--no-install"`},
		{[]string{"--no-install"}, `Missing URL or command after: "--no-install"`},
		{[]string{"--no-install=yes"}, `Unknown command or option: "--no-install=yes"`},
		{[]string{"--port", "--no-install", sample}, `Invalid port: "--no-install"`},
		{[]string{"update", "--force"}, `Unexpected argument: "--force"`},
		{[]string{"doctor", "x"}, `Unexpected argument: "x"`},
		{[]string{"images", "--all"}, `Unexpected argument: "--all"`},
		{[]string{"completion"}, "Missing shell after: \"completion\"\n  clonejail completion bash\n  clonejail completion zsh\n  clonejail completion fish\n"},
		{[]string{"completion", "tcsh"}, "Invalid shell: \"tcsh\"\n  clonejail completion bash\n  clonejail completion zsh\n  clonejail completion fish\n"},
		{[]string{"completion", ""}, `Invalid shell: ""`},
		{[]string{"completion", "zsh", "x"}, `Unexpected argument: "x"`},
		{[]string{"completion", "zsh", "--port", "3000"}, `Unexpected argument: "--port"`},
		{[]string{"--browser", "none", "completion", "zsh"}, `Unexpected argument: "--browser"`},
		{[]string{"completion", "zsh", "--no-install"}, `Unexpected argument: "--no-install"`},
		// There is only one engine
		{[]string{"--engine", "docker"}, `Unknown command or option: "--engine"`},
	} {
		if status, stdout, stderr := run(test.args...); status != 2 || stdout != "" || !strings.Contains(stderr, test.want) {
			t.Errorf("%q: status %d, stdout %q, stderr %q", test.args, status, stdout, stderr)
		}
	}
}

// The scope is closed: these commands of the predecessor do not come back.
func TestNoOtherCommands(t *testing.T) {
	for _, command := range []string{"run", "check", "stop", "kill", "shell", "logs", "help", "version"} {
		if status, stdout, _ := run(command); status != 2 || stdout != "" {
			t.Errorf("%s: status %d, stdout %q", command, status, stdout)
		}
	}
}
