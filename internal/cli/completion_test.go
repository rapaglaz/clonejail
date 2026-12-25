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

	// The first call finds the command, the second one gets the options of this command.
	const options = `_arguments() { [[ $1 == -C ]] && return 1; print -l -- "$@" }; CURRENT=$2; words=(${=3}); source "$1"`
	for _, test := range []struct {
		current, line string // the position of the cursor, where 1 is the command or the URL
		want          bool
	}{
		{"2", sample, true}, {"4", sample + " --port 3000", true},
		{"2", "open", false}, {"3", "open done-aaaa", true}, {"5", "open done-aaaa --port 3000", true},
		{"2", "reopen", false}, {"3", "reopen done-aaaa", true},
		{"3", "open --browser", false}, {"4", "open --browser firefox", false},
	} {
		out := shell(t, "zsh", "-fc", options, "zsh", file, test.current, test.line)
		port, browser := strings.Contains(out, "--port["), strings.Contains(out, "--browser[Browser of the editor]:browser:("+browserNames()+")\n")
		if port != test.want || browser != test.want || strings.Contains(out, "--browser") != test.want {
			t.Errorf("%s at %s: %q", test.line, test.current, out)
		}
		if !strings.HasPrefix(test.line, sample) && !strings.Contains(out, "_clonejail_sessions") {
			t.Errorf("%s offers no sessions: %q", test.line, out)
		}
	}
	if out := shell(t, "zsh", "-fc", options, "zsh", file, "2", "purge"); !strings.Contains(out, "--all") || strings.Contains(out, "--browser") {
		t.Error(out)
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
	for _, start := range []string{"clonejail https://example.com/o/x", "clonejail open done-aaaa", "clonejail reopen done-aaaa"} {
		for _, test := range []struct{ typed, want string }{
			{" --", "--browser --port"},
			{" --port 3000 --", "--browser"},
			{" --browser firefox --", "--port"},
			{" --browser firefox --port 3000 --", ""},
			{" --browser ", browserNames()},
			{" --port 3000 --browser ", browserNames()},
			{" --port ", ""},
			{" --browser=fire", ""},
			{" --port 3000 --browser=fi", ""},
		} {
			var got []string
			for _, line := range strings.Split(strings.TrimSpace(complete(start+test.typed)), "\n") {
				word, _, _ := strings.Cut(line, "\t")
				got = append(got, word)
			}
			if strings.Join(got, " ") != test.want {
				t.Errorf("%s%s: got %q, want %q", start, test.typed, got, test.want)
			}
		}
	}
	for _, line := range []string{"clonejail open --browser ", "clonejail open --port --"} {
		if out := complete(line); out != "" {
			t.Errorf("%s: %q", line, out)
		}
	}
	for _, line := range []string{"clonejail purge done-aaaa --", "clonejail open --", "clonejail list --"} {
		if out := complete(line); strings.Contains(out, "--browser") {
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
