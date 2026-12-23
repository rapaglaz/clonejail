package cli

import (
	"bytes"
	"strings"
	"testing"
)

func run(args ...string) (status int, stdout, stderr string) {
	var out, err bytes.Buffer
	status = Run(args, &out, &err)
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
		{[]string{"unknown"}, `Unknown command or option: "unknown"`},
		{[]string{"--unknown"}, `Unknown command or option: "--unknown"`},
		{[]string{""}, `Unknown command or option: ""`},
		{[]string{"--unknown", "help"}, `Unknown command or option: "--unknown"`},
		{[]string{"help", "--unknown"}, `Unexpected argument: "--unknown"`},
		{[]string{"--version", "x"}, `Unexpected argument: "x"`},
		{[]string{"\x1b[31m"}, `Unknown command or option: "\x1b[31m"`},
		// There is only one engine
		{[]string{"--engine", "docker"}, `Unknown command or option: "--engine"`},
	} {
		if status, stdout, stderr := run(test.args...); status != 2 || stdout != "" || !strings.Contains(stderr, test.want) {
			t.Errorf("%q: status %d, stdout %q, stderr %q", test.args, status, stdout, stderr)
		}
	}
}

// A command moves out of this list when it works. Until then the help must not promise it.
func TestPlannedCommands(t *testing.T) {
	for _, command := range []string{"run", "list", "check", "stop", "kill", "update"} {
		if status, stdout, _ := run(command); status != 2 || stdout != "" {
			t.Errorf("%s: status %d, stdout %q", command, status, stdout)
		}
		if strings.Contains(usage, "clonejail "+command) {
			t.Errorf("the help shows %s", command)
		}
	}
}
