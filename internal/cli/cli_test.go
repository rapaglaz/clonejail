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
	for _, args := range [][]string{nil, {"help"}, {"-h"}, {"--help"}} {
		if status, stdout, stderr := run(args...); status != 0 || stdout != usage || stderr != "" {
			t.Errorf("%q: status %d, stdout %q, stderr %q", args, status, stdout, stderr)
		}
	}
}

func TestVersion(t *testing.T) {
	for _, command := range []string{"version", "--version"} {
		status, stdout, stderr := run(command)
		if fields := strings.Fields(stdout); status != 0 || len(fields) != 2 || fields[0] != "clonejail" || stderr != "" {
			t.Errorf("%s: status %d, stdout %q, stderr %q", command, status, stdout, stderr)
		}
	}
}

func TestWrongArguments(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string // the part of the message that names the problem
	}{
		{[]string{"unknown"}, `Unknown command or option: "unknown"`},
		{[]string{"--unknown"}, `Unknown command or option: "--unknown"`},
		{[]string{""}, `Unknown command or option: ""`},
		{[]string{"--unknown", "help"}, `Unknown command or option: "--unknown"`},
		{[]string{"help", "--unknown"}, `Unexpected argument: "--unknown"`},
		{[]string{"--version", "x"}, `Unexpected argument: "x"`},
		{[]string{"\x1b[31m"}, `Unknown command or option: "\x1b[31m"`},
		{[]string{"open"}, `Missing name after: "open"`},
		{[]string{"open", ""}, `Invalid name: ""`},
		{[]string{"open", "../x"}, `Invalid name: "../x"`},
		{[]string{"clean", ""}, `Unexpected argument: ""`},
		{[]string{"clean", "x"}, "clonejail purge x"},
		{[]string{"clean", "--all"}, `Unexpected argument: "--all"`},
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
		{[]string{"update", "--force"}, `Unexpected argument: "--force"`},
		{[]string{"doctor", "x"}, `Unexpected argument: "x"`},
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
	for _, command := range []string{"run", "check", "stop", "kill", "shell", "logs"} {
		if status, stdout, _ := run(command); status != 2 || stdout != "" {
			t.Errorf("%s: status %d, stdout %q", command, status, stdout)
		}
	}
}
