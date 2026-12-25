package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// Tests replace it, because CI can run on an older macOS.
var macOS = func() (string, error) { return syscall.Sysctl("kern.osproductversion") }

// doctor only reads. It returns false when something is missing to run a session.
func (s session) doctor(ctx context.Context, home string) bool {
	healthy := true
	bad := func(format string, args ...any) {
		healthy = false
		s.out.fail(format, args...)
	}

	version, err := macOS()
	major, _ := strconv.Atoi(strings.Split(version, ".")[0])
	if err != nil || major < 26 || runtime.GOARCH != "arm64" {
		bad("macOS 26 or later on Apple silicon is required, found macOS %q on %s", version, runtime.GOARCH)
	} else {
		s.out.done("macOS %s on Apple silicon", version)
	}

	if info, err := os.Stat(s.state); errors.Is(err, os.ErrNotExist) {
		s.out.done("State directory: created with the first session")
	} else if err != nil || !info.IsDir() || syscall.Access(s.state, 7) != nil {
		bad("State directory is not usable: %s", s.state)
	} else {
		s.out.done("State directory %s", s.state)
	}

	var installed []string
	for _, b := range browsers {
		if b.installed(home) {
			installed = append(installed, b.name)
		}
	}
	if len(installed) > 0 {
		s.out.done("Browsers: %s", strings.Join(installed, ", "))
	}
	if !browsers[0].installed(home) {
		s.out.warn("%s not found. Choose another browser with --browser, or open the printed link in a private window.", browsers[0].app)
	}

	if _, err := exec.LookPath("container"); err != nil {
		bad("Apple container is not installed: https://github.com/apple/container\n  Image and sessions were not checked.")
		return false
	}
	if s.available(ctx) != nil {
		bad("The service of Apple container does not run. Start it with: container system start\n  Image and sessions were not checked.")
		return false
	}
	s.out.done("Apple container runs")
	if found, err := s.hasImage(ctx); err != nil {
		bad("Cannot check the image: %v", err)
	} else if found {
		s.out.done("Image %s", imageTag())
	} else {
		bad("Image %s is missing. Build it with: clonejail update", imageTag())
	}

	entries, err := s.entries(ctx)
	if err != nil {
		bad("Cannot read the sessions: %v", err)
		return false
	}
	for _, e := range entries {
		switch e.status {
		case active, saved:
			s.out.done("Session %s: %s", e.name, e.status)
		case interrupted, incomplete:
			s.out.warn("Session %s: %s. Remove the leftovers with: clonejail clean", e.name, e.status)
		default:
			s.out.warn("Session %s: unknown, %s.%s", e.name, e.problem, e.advice())
		}
	}
	return healthy
}

func (e entry) advice() string {
	if e.owner == "" {
		return " Inspect it with: container inspect, container volume inspect"
	}
	text := "\n  clonejail does not touch it. To delete it with its code, check ownership first, then run in this order:"
	if len(e.roles) > 0 {
		text += "\n  " + strings.ReplaceAll(e.manual(e.roles...), "\n", "\n  ")
	}
	if _, err := os.Lstat(e.file()); err == nil {
		text += "\n  rm " + e.file()
	}
	return text
}
