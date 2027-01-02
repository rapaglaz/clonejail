package cli

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/rapaglaz/clonejail/completions"
)

const shells = "bash fish zsh"

// The shells ask for the script at every start, so it must not need Apple container, a home directory or a terminal.
func TestCompletion(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("PATH", "")
	t.Setenv(browserVariable, "unknown")
	for _, name := range strings.Fields(shells) {
		want := read("../../completions/clonejail." + name)
		for _, command := range []string{"completion", "completions"} {
			if status, stdout, stderr := run(command, name); status != 0 || want == "" || stdout != want || stderr != "" {
				t.Errorf("%s %s: status %d, stdout %q, stderr %q", command, name, status, stdout, stderr)
			}
		}
	}
	if _, ok := completions.Script("fish/../fish"); ok {
		t.Error("found a script for a path")
	}
}

// Somebody who types the command needs the line for the configuration, and not the script.
func TestCompletionInTerminal(t *testing.T) {
	for name, want := range map[string][]string{
		"fish": {"~/.config/fish/config.fish", "\r\n  clonejail completion fish | source\r\n"},
		"zsh":  {"~/.zshrc", "after compinit", "\r\n  autoload -Uz compinit && compinit\r\n", "\r\n  eval \"$(clonejail completion zsh)\"\r\n"},
		"bash": {"~/.bashrc", "add the line to ~/.bash_profile instead", "\r\n  eval \"$(clonejail completion bash)\"\r\n"},
	} {
		f := setup(t, "")
		t.Setenv("NO_COLOR", "1")
		c := f.console(t, "completion", name)
		status, out := c.end(t), c.String()
		for _, text := range append(want, "clonejail completion "+name+" | cat") {
			if !strings.Contains(out, text) {
				t.Errorf("%s: no %q in %q", name, text, out)
			}
		}
		// Only somebody with a checkout of this repository knows the tasks of mise
		if strings.Contains(out, "mise") || strings.Contains(out, "\r\n\r\n\r\n") {
			t.Errorf("%s: %q", name, out)
		}
		if script, _ := completions.Script(name); status != 0 || strings.Contains(out, strings.Split(script, "\n")[0]) || f.get("calls") != "" {
			t.Errorf("%s: status %d, %q, calls %q", name, status, out, f.get("calls"))
		}
	}
}

const listed = `#!/bin/sh
[ "$*" = list ] || exit 1
cat <<'LIST'
NAME          STATE        PORT  URL
done-aaaa     saved        4200  https://example.com/o/done
left-bbbb     interrupted  4200  https://example.com/o/left
half-cccc     incomplete   4200  https://example.com/o/half
busy-dddd     active       4200  https://example.com/o/busy
odd-eeee      unknown
LIST
`

// The shells get a clonejail with a fixed list. A table that changes its columns breaks TestListColumns.
func shell(t *testing.T, name string, args ...string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		// A skip in CI would hide that nothing tests this completion
		if os.Getenv("CI") != "" {
			t.Fatal(name, "is not installed")
		}
		t.Skip(name, "is not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/clonejail", []byte(listed), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), path, args...)
	cmd.Env = append(os.Environ(), "PATH="+dir+":/usr/bin:/bin", "HOME="+dir, "XDG_CONFIG_HOME="+dir, "XDG_DATA_HOME="+dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
	return string(out)
}

func offered(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, name := range []string{"done-aaaa", "left-bbbb", "half-cccc", "busy-dddd", "odd-eeee"} {
		if strings.Contains(out, name) != strings.Contains(strings.Join(want, " "), name) {
			t.Errorf("want only %v, got %q", want, out)
			return
		}
	}
}

func TestZshCompletion(t *testing.T) {
	const file = "../../completions/clonejail.zsh"
	shell(t, "zsh", "-n", file)
	// Only the functions of the completion system are replaced.
	const stub = `compdef() { }; _arguments() { return 0 }; _message() { print none }; _describe() { print -l -- ${(P)argv[-1]} }; source "$1"; shift; _clonejail_sessions "$@"`
	offered(t, shell(t, "zsh", "-fc", stub, "zsh", file, "saved", "interrupted"), "done-aaaa", "left-bbbb")
	offered(t, shell(t, "zsh", "-fc", stub, "zsh", file, "saved", "interrupted", "incomplete"), "done-aaaa", "left-bbbb", "half-cccc")

	// The words before the cursor. The last word is empty, as after a space.
	const options = `_arguments() { print -r -- "words: $words[1,CURRENT-1]"; print -l -- "$@" }; words=(clonejail ${=2} ""); CURRENT=$#words; compdef() { }; source "$1"; _clonejail`
	for _, test := range []struct{ line, words, options, next string }{
		{"", "", "--port --browser --no-install", "_clonejail_commands"},
		{"--browser firefox", "", "--port --no-install", "_clonejail_commands"},
		{"--port 3000 --browser firefox", "", "--no-install", "_clonejail_commands"},
		{"--browser", " --browser", "--port --browser --no-install", "_clonejail_commands"},
		{"--port 3000 --browser", " --browser", "--browser --no-install", "_clonejail_commands"},
		{sample, " " + sample, "--port --browser --no-install", ""},
		{sample + " --port 3000", " " + sample, "--browser --no-install", ""},
		{"--port 3000 " + sample + " --browser", " " + sample + " --browser", "--browser --no-install", ""},
		{"open", " open", "--port --browser", "_clonejail_sessions saved interrupted"},
		{"--port 3000 open --browser firefox", " open", "", "_clonejail_sessions saved interrupted"},
		{"open --browser", " open --browser", "--port --browser", "_clonejail_sessions saved interrupted"},
		{"reopen --port 3000 done-aaaa", " reopen done-aaaa", "--browser", "_clonejail_sessions saved interrupted"},
		{"open done-aaaa --browser", " open done-aaaa --browser", "--port --browser", "_clonejail_sessions saved interrupted"},
		{"purge", " purge", "", "_clonejail_sessions saved interrupted incomplete"},
		{"--no-install", "", "--port --browser", "_clonejail_commands"},
		{"--no-install --port 3000 " + sample, " " + sample, "--browser", ""},
		{sample + " --no-install --browser", " " + sample + " --browser", "--port --browser", ""},
	} {
		out := shell(t, "zsh", "-fc", options, "zsh", file, test.line)
		var found []string
		for _, option := range []string{"--port[Port of the application]:port: \n", "--browser[Browser of the editor]:browser:(" + browserNames() + ")\n", "--no-install[Skip the dependencies]\n"} {
			if strings.Contains(out, option) {
				name, _, _ := strings.Cut(option, "[")
				found = append(found, name)
			}
		}
		if got := strings.Join(found, " "); got != test.options || !strings.Contains(out, "words: clonejail"+test.words+"\n") {
			t.Errorf("%s: options %q in %q", test.line, got, out)
		}
		if test.next != "" && !strings.Contains(out, ": "+test.next+"\n") || test.next == "" && strings.Contains(out, "_clonejail_") {
			t.Errorf("%s: want %q in %q", test.line, test.next, out)
		}
	}
	// The program refuses options for these commands and after a surplus word
	for _, line := range []string{"list", "images", "--port 3000 purge", "--port 3000 clean", "clean", "clean --all", "--browser firefox list", "list --browser", "--version", sample + " y", "open x y", "open x y --browser", "--no-install open", "completion zsh x", "--port 3000 completion", "completion --browser", "open --no-install", "open x --no-install", "--no-install purge"} {
		if out := shell(t, "zsh", "-fc", options, "zsh", file, line); out != "" {
			t.Errorf("%s: %q", line, out)
		}
	}
	const commands = `_arguments() { _clonejail_commands }; _describe() { print -l -- ${(P)argv[-1]} }; words=(clonejail ${=2} ""); CURRENT=$#words; compdef() { }; source "$1"; _clonejail`
	for line, want := range map[string]bool{"": true, "--port 3000": false} {
		if out := shell(t, "zsh", "-fc", commands, "zsh", file, line); !strings.Contains(out, "open:") || strings.Contains(out, "list:") != want || strings.Contains(out, "images:") != want || strings.Contains(out, "purge:") != want {
			t.Errorf("%q: %q", line, out)
		}
	}
	for line, want := range map[string]bool{"": true, "--port 3000": false, "--no-install": false, "--browser": false, "open": false, "--help": false} {
		if out := shell(t, "zsh", "-fc", options, "zsh", file, line); strings.Contains(out, "--help[") != want || strings.Contains(out, "--version[") != want {
			t.Errorf("--help and --version after %q: %q", line, out)
		}
	}
	if out := shell(t, "zsh", "-fc", "_message() { print -r -- $1 }; "+commands, "zsh", file, "--no-install"); out != "URL\n" {
		t.Errorf("commands after --no-install: %q", out)
	}
	// Zsh inserts a single offer at once, so --all must wait for a dash. The list above has the empty word.
	const typed = `_arguments() { print -l -- "$@" }; words=(clonejail clean "$2"); CURRENT=3; compdef() { }; source "$1"; _clonejail`
	for _, word := range []string{"-", "--a"} {
		if out := shell(t, "zsh", "-fc", typed, "zsh", file, word); !strings.Contains(out, "\n--all[") {
			t.Errorf("clean %s: %q", word, out)
		}
	}
	for _, command := range []string{"completion", "completions"} {
		if out := shell(t, "zsh", "-fc", options, "zsh", file, command); !strings.Contains(out, "\n2:shell:("+shells+")\n") {
			t.Errorf("shells of %s: %q", command, out)
		}
	}
	// The two ways of the documentation: eval in .zshrc, and a file in fpath that zsh loads at the first Tab
	if out := shell(t, "zsh", "-fc", `autoload -Uz compinit; compinit -u -D; eval "$(<$1)"; print -r -- $_comps[clonejail]`, "zsh", file); out != "_clonejail\n" {
		t.Errorf("eval: %q", out)
	}
	const autoload = `cp "$1" "$HOME/_clonejail"; fpath=("$HOME" $fpath); autoload -Uz compinit; compinit -u -D; print -r -- $_comps[clonejail]
		_arguments() { print -r -- called }; words=(clonejail ""); CURRENT=2; _clonejail; _clonejail`
	if out := shell(t, "zsh", "-fc", autoload, "zsh", file); out != "_clonejail\ncalled\ncalled\n" {
		t.Errorf("autoload: %q", out)
	}
}

func browserNames() string {
	var names []string
	for _, b := range browsers {
		names = append(names, b.name)
	}
	return strings.Join(names, " ")
}

func TestFishCompletion(t *testing.T) {
	testCompletion(t, func(t *testing.T, line string) string {
		return shell(t, "fish", "--no-config", "-c", `source ../../completions/clonejail.fish; complete -C $argv[1]`, line)
	})
}

// The bash of macOS is the oldest one that must work. A newer one in PATH is tested too.
func TestBashCompletion(t *testing.T) {
	for _, bash := range []string{"/bin/bash", "bash"} {
		t.Run(strings.ReplaceAll(bash, "/", "_"), func(t *testing.T) {
			const file = "../../completions/clonejail.bash"
			const complete = `eval "$(<"$1")"; COMP_LINE=$2; COMP_POINT=${3:-${#2}}; _clonejail; ((${#COMPREPLY[@]} == 0)) || printf '%s\n' "${COMPREPLY[@]}"`
			testCompletion(t, func(t *testing.T, line string) string {
				return shell(t, bash, "--norc", "-c", complete, "bash", file, line)
			})
			if out := shell(t, bash, "--norc", "-c", `eval "$(<"$1")"; complete -p clonejail`, "bash", file); out != "complete -F _clonejail clonejail\n" {
				t.Errorf("not registered: %q", out)
			}
			if out := shell(t, bash, "--norc", "-c", complete, "bash", file, "clonejail pur done-aaaa", "13"); out != "purge\n" {
				t.Errorf("cursor in the line: %q", out)
			}
			if out := shell(t, bash, "--norc", "--posix", "-c", complete, "bash", file, "clonejail open d"); out != "done-aaaa\n" {
				t.Errorf("POSIX mode: %q", out)
			}
			files := t.TempDir()
			write(files+"/some file", "")
			if err := os.Mkdir(files+"/sub", 0o700); err != nil {
				t.Fatal(err)
			}
			for line, want := range map[string]string{
				"clonejail completion fish > " + files + "/so": files + "/some\\ file\n",
				"clonejail list >" + files + "/su":             files + "/sub/\n",
				"clonejail list 2>> " + files + "/su":          files + "/sub/\n",
				"clonejail completion fish > " + files + "/x ": "",
				"clonejail list 2>/dev/null ":                  "",
				"clonejail 2>/dev/null open > out d":           "done-aaaa\n",
			} {
				if out := shell(t, bash, "--norc", "-c", complete, "bash", file, line); out != want {
					t.Errorf("%s: got %q, want %q", line, out, want)
				}
			}
			// The options of the user must not change the result
			if out := shell(t, bash, "--norc", "-uc", "IFS=:; "+complete, "bash", file, "clonejail open d"); out != "done-aaaa\n" {
				t.Errorf("set -u and IFS: %q", out)
			}
		})
	}
}

// The cases that fish and bash share. Complete returns one offer in each line, a description can follow after a tab.
func testCompletion(t *testing.T, run func(t *testing.T, line string) string) {
	t.Helper()
	complete := func(line string) string { return run(t, line) }
	words := func(line string) string {
		var got []string
		for _, line := range strings.Split(strings.TrimSpace(complete(line)), "\n") {
			word, _, _ := strings.Cut(line, "\t")
			got = append(got, word)
		}
		slices.Sort(got)
		return strings.Join(got, " ")
	}
	offered(t, complete("clonejail open "), "done-aaaa", "left-bbbb")
	offered(t, complete("clonejail purge "), "done-aaaa", "left-bbbb", "half-cccc")
	offered(t, complete("clonejail clean "))
	for _, command := range []string{"purge", "clean"} {
		if out := words("clonejail " + command + " --"); out != "--all" {
			t.Errorf("options of %s: %q", command, out)
		}
		if out := words("clonejail " + command + " --all --"); out != "" {
			t.Errorf("options of %s after --all: %q", command, out)
		}
	}
	offered(t, complete("clonejail open done-aaaa "))
	offered(t, complete("clonejail list "))
	if out := complete("clonejail "); !strings.Contains(out, "doctor") || strings.Contains(out, "kill") {
		t.Error(out)
	}
	for line, want := range map[string]bool{"clonejail open done-aaaa --": true, "clonejail https://example.com/o/x --": true, "clonejail purge done-aaaa --": false} {
		if out := complete(line); strings.Contains(out, "--port") != want {
			t.Errorf("%s: %q", line, out)
		}
	}
	for _, start := range []string{"clonejail", "clonejail open", "clonejail https://example.com/o/x", "clonejail open done-aaaa", "clonejail reopen done-aaaa"} {
		for _, test := range []struct{ typed, open, download string }{
			{" --", "--browser --port", "--browser --no-install --port"},
			{" --port 3000 --", "--browser", "--browser --no-install"},
			{" --browser firefox --", "--port", "--no-install --port"},
			{" --browser firefox --port 3000 --", "", "--no-install"},
			{" --browser ", browserNames(), browserNames()},
			{" --port 3000 --browser ", browserNames(), browserNames()},
			{" --port ", "", ""},
			{" --browser=fire", "", ""},
			{" --port 3000 --browser=fi", "", ""},
			{" --browser firefox --browser ", "", ""},
		} {
			want := test.download
			if strings.Contains(start, "open") {
				want = test.open
			}
			if start == "clonejail" && test.typed == " --" {
				want = "--browser --help --no-install --port --version"
			}
			if got := words(start + test.typed); got != want {
				t.Errorf("%s%s: got %q, want %q", start, test.typed, got, want)
			}
		}
	}
	for line, want := range map[string]string{
		"clonejail --no-install --": "--browser --port", "clonejail https://example.com/o/x --no-install --port 3000 --": "--browser",
		"clonejail --no-install https://example.com/o/x --browser ": browserNames(), "clonejail --no-install ": "",
		"clonejail ": "clean completion doctor images list open purge update", "clonejail --h": "--help", "clonejail --v": "--version", "clonejail open --h": "",
		"clonejail --port 3000 ": "open", "clonejail completion ": shells, "clonejail completions ": shells, "clonejail completion z": "zsh", "clonejail open do": "done-aaaa",
	} {
		if got := words(line); got != want {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
	}
	offered(t, complete("clonejail --port 3000 open --browser firefox "), "done-aaaa", "left-bbbb")
	offered(t, complete("clonejail --port 3000 open done-aaaa "))
	// The program refuses options for the other commands and after a surplus word
	for _, line := range []string{"clonejail purge done-aaaa --", "clonejail list --", "clonejail images --", "clonejail list --browser ", "clonejail --port 3000 purge ", "clonejail --version --",
		"clonejail https://example.com/o/x y --", "clonejail open x y --", "clonejail open x y --browser ",
		"clonejail --no-install open ", "clonejail open x --no-install --", "clonejail --no-install purge ",
		"clonejail completion bash ", "clonejail completion --", "clonejail --port 3000 completion ", "clonejail completion --browser "} {
		if out := complete(line); out != "" {
			t.Errorf("%s: %q", line, out)
		}
	}
}

// The completions read the name, the state and the URL from these columns.
func TestListColumns(t *testing.T) {
	f := setup(t, "")
	s := f.seed(t, sample, "R", "work")
	_, out, _ := run("list")
	lines := strings.Split(out, "\n")
	if len(lines) != 3 || strings.Join(strings.Fields(lines[1]), " ") != s.title()+" saved 4300 "+sample {
		t.Fatal(out)
	}
}
