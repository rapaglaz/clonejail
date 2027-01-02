package cli

import (
	"strings"
	"syscall"
	"testing"
)

const startCall = "system start --enable-kernel-install\n"

// Each command that needs the service starts it once and then does its work.
func TestServiceStart(t *testing.T) {
	for _, test := range []struct{ command, waits, keys, want string }{
		{sample, "browser", "\x03", "volume create "},
		{"open", "browser", "\x03", "--network none"},
		{"update", "[Y/n] ", "\n", "build "},
		{"clean", "[y/N] ", "y\n", "delete --force "},
		{"purge", "[y/N] ", "y\n", "volume delete "},
		{"list", "", "", "volume list "},
		{"images", "", "", "image list "},
	} {
		for _, fault := range []string{"off", ""} {
			t.Run(test.command+" "+fault, func(t *testing.T) {
				f := setup(t, fault)
				args := []string{test.command}
				if test.command != sample {
					s := f.seed(t, sample, "R", "work", "vm")
					if test.command == "open" || test.command == "purge" {
						args = append(args, s.title())
					}
				}
				c := f.console(t, args...)
				switch test.waits {
				case "":
				case "browser":
					f.editor(t)
					f.wait(t, "opened")
					c.press(t, test.keys)
					c.expect(t, "[y/N] ")
					c.press(t, "\n")
				default:
					c.expect(t, test.waits)
					c.press(t, test.keys)
				}
				status, calls := c.end(t), f.get("calls")
				if status != 0 || !strings.Contains(calls, test.want) {
					t.Fatalf("status %d, want %q in\n%s\n%s", status, test.want, calls, c)
				}
				starts := 0
				if fault == "off" {
					starts = 1
				}
				if strings.Count(calls, startCall) != starts || strings.Contains(c.String(), "Starting Apple container") != (starts == 1) {
					t.Errorf("want %d starts in\n%s\n%s", starts, calls, c)
				}
			})
		}
	}
}

// Doctor changes nothing, the completions call list without a terminal, and an unclear answer is not a stopped service.
func TestServiceNotStarted(t *testing.T) {
	for _, test := range []struct{ fault, command string }{
		{"off", "doctor"}, {"off", "list"}, {"off", "images"},
		{"not-running", sample}, {"no-json", sample}, {"other-code", sample},
	} {
		t.Run(test.fault+" "+test.command, func(t *testing.T) {
			f := setup(t, test.fault)
			status, out, msg := run(test.command)
			if status != 1 || !strings.Contains(out+msg, "container system start") {
				t.Errorf("status %d, no hint in %s%s", status, out, msg)
			}
			if calls := f.get("calls"); calls != "system status --format json\n" {
				t.Errorf("more than the check of the service\n%s", calls)
			}
		})
	}
	t.Run("doctor in a terminal", func(t *testing.T) {
		f := setup(t, "off")
		c := f.console(t, "doctor")
		if status := c.end(t); status != 1 || !strings.Contains(c.String(), "not running") || strings.Contains(f.get("calls"), "system start") {
			t.Error(status, c, f.get("calls"))
		}
	})
}

// Without the program its own command cannot help.
func TestNotInstalled(t *testing.T) {
	f := setup(t, "")
	f.forget("container")
	for _, command := range []string{"list", "images", "clean", "update", sample} {
		status, out, msg := run(command)
		if status != 1 || !strings.Contains(msg, "Apple container is not installed\nGet it from: https://github.com/apple/container\n") || strings.Contains(out+msg, "system start") {
			t.Errorf("%s: status %d, %s%s", command, status, out, msg)
		}
	}
}

// Only the answer "unregistered" proves that the service does not run.
func TestDoctorUnclearService(t *testing.T) {
	for _, fault := range []string{"not-running", "no-json", "other-code"} {
		setup(t, fault)
		status, out, _ := run("doctor")
		if status != 1 || strings.Contains(out, "✗ Apple container  not running") || !strings.Contains(out, "✗ Apple container  state unknown\n") || !strings.Contains(out, "container system status") {
			t.Errorf("%s: status %d, %s", fault, status, out)
		}
	}
	setup(t, "off")
	if status, out, _ := run("doctor"); status != 1 || !strings.Contains(out, "✗ Apple container  not running\n") {
		t.Errorf("control: status %d, %s", status, out)
	}
}

// A VPN can turn off the forwarding while the service runs. Then a download waits for minutes and names only the server.
func TestDoctorNetwork(t *testing.T) {
	real := forwarding
	t.Cleanup(func() { forwarding = real })
	for _, test := range []struct {
		fault string
		value uint32
		err   error
		want  string
	}{
		{"", 1, nil, "  ✓ Network          IPv4 of the VMs is forwarded\n"},
		{"", 0, nil, "  ! Network          IPv4 of the VMs is not forwarded, so downloads can fail\n"},
		{"", 0, syscall.ENOENT, "  ! Network          Cannot check the forwarding of IPv4: no such file or directory\n"},
		{"off", 0, nil, ""}, // normal without the service
	} {
		setup(t, test.fault)
		forwarding = func() (uint32, error) { return test.value, test.err }
		status, out, _ := run("doctor")
		if !strings.Contains(out, test.want) || strings.Contains(out, "Network") != (test.want != "") {
			t.Errorf("%+v: %s", test, out)
		}
		if off := test.value == 0 && test.err == nil && test.fault == ""; strings.Contains(out, "sudo sysctl -w net.inet.ip.forwarding=1\n") != off {
			t.Errorf("%+v: wrong advice %s", test, out)
		}
		// IPv6 and saved code can still work, so it is only a warning.
		if test.fault == "" && (status != 0 || !strings.HasSuffix(out, "\nclonejail is ready.\n")) {
			t.Errorf("%+v: status %d, %s", test, status, out)
		}
	}
}

func TestServiceStartFails(t *testing.T) {
	for _, test := range []struct{ fault, want string }{
		{"start-fails", "not started completely: exit status 1"},
		{"start-useless", "the service of Apple container is not registered"},
		{"hang-start", "not started completely: stopped by signal: interrupt"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			f := setup(t, test.fault)
			c := f.console(t, sample)
			if test.fault == "hang-start" {
				f.wait(t, "waiting")
				c.press(t, "\x03")
			}
			status, calls := c.end(t), f.get("calls")
			if status != 1 || !strings.Contains(c.String(), test.want) || !strings.Contains(c.String(), "with: container system start") {
				t.Errorf("status %d, want %q in %s", status, test.want, c)
			}
			if strings.Count(calls, startCall) != 1 || strings.Contains(calls, "image list") || strings.Contains(calls, "volume create") || f.states() != "" {
				t.Errorf("continued without the service\n%s", calls)
			}
		})
	}
}
