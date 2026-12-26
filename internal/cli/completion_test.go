package cli

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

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
	const stub = `_arguments() { return 0 }; _message() { print none }; _describe() { print -l -- ${(P)argv[-1]} }; source "$1"; shift; _clonejail_sessions "$@"`
	offered(t, shell(t, "zsh", "-fc", stub, "zsh", file, "saved", "interrupted"), "done-aaaa", "left-bbbb")
	offered(t, shell(t, "zsh", "-fc", stub, "zsh", file, "saved", "interrupted", "incomplete"), "done-aaaa", "left-bbbb", "half-cccc")

	// The words before the cursor. The last word is empty, as after a space.
	const options = `_arguments() { print -r -- "words: $words[1,CURRENT-1]"; print -l -- "$@" }; words=(clonejail ${=2} ""); CURRENT=$#words; source "$1"`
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
	for _, line := range []string{"list", "--port 3000 purge", "--browser firefox list", "list --browser", "--version", sample + " y", "open x y", "open x y --browser", "--no-install open", "open --no-install", "open x --no-install", "--no-install purge"} {
		if out := shell(t, "zsh", "-fc", options, "zsh", file, line); out != "" {
			t.Errorf("%s: %q", line, out)
		}
	}
	const commands = `_arguments() { _clonejail_commands }; _describe() { print -l -- ${(P)argv[-1]} }; words=(clonejail ${=2} ""); CURRENT=$#words; source "$1"`
	for line, want := range map[string]bool{"": true, "--port 3000": false} {
		if out := shell(t, "zsh", "-fc", commands, "zsh", file, line); !strings.Contains(out, "open:") || strings.Contains(out, "list:") != want || strings.Contains(out, "purge:") != want {
			t.Errorf("%q: %q", line, out)
		}
	}
	if out := shell(t, "zsh", "-fc", "_message() { print -r -- $1 }; "+commands, "zsh", file, "--no-install"); out != "URL\n" {
		t.Errorf("commands after --no-install: %q", out)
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
	complete := func(line string) string {
		return shell(t, "fish", "--no-config", "-c", `source ../../completions/clonejail.fish; complete -C $argv[1]`, line)
	}
	offered(t, complete("clonejail open "), "done-aaaa", "left-bbbb")
	offered(t, complete("clonejail purge "), "done-aaaa", "left-bbbb", "half-cccc")
	offered(t, complete("clonejail clean "))
	if out := complete("clonejail purge --"); !strings.Contains(out, "--all") {
		t.Error(out)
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
			var got []string
			for _, line := range strings.Split(strings.TrimSpace(complete(start+test.typed)), "\n") {
				word, _, _ := strings.Cut(line, "\t")
				got = append(got, word)
			}
			want := test.download
			if strings.Contains(start, "open") {
				want = test.open
			}
			if strings.Join(got, " ") != want {
				t.Errorf("%s%s: got %q, want %q", start, test.typed, got, want)
			}
		}
	}
	for line, want := range map[string]string{
		"clonejail --no-install --": "--browser --port", "clonejail https://example.com/o/x --no-install --port 3000 --": "--browser",
		"clonejail --no-install https://example.com/o/x --browser ": browserNames(), "clonejail --no-install ": "",
	} {
		var got []string
		for _, line := range strings.Split(strings.TrimSpace(complete(line)), "\n") {
			word, _, _ := strings.Cut(line, "\t")
			got = append(got, word)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
	}
	offered(t, complete("clonejail --port 3000 open --browser firefox "), "done-aaaa", "left-bbbb")
	offered(t, complete("clonejail --port 3000 open done-aaaa "))
	// The program refuses options for the other commands and after a surplus word
	if out := complete("clonejail --port 3000 "); !strings.HasPrefix(out, "open\t") || strings.Count(out, "\n") != 1 {
		t.Errorf("%q", out)
	}
	for _, line := range []string{"clonejail purge done-aaaa --", "clonejail list --", "clonejail list --browser ", "clonejail --port 3000 purge ", "clonejail --version --",
		"clonejail https://example.com/o/x y --", "clonejail open x y --", "clonejail open x y --browser ",
		"clonejail --no-install open ", "clonejail open x --no-install --", "clonejail --no-install purge "} {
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
