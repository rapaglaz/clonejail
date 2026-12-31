package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// Tests replace it, because CI can run on an older macOS.
var macOS = func() (string, error) { return syscall.Sysctl("kern.osproductversion") }

// Tests replace it, because a VPN or a stopped service changes the value on the Mac.
var forwarding = func() (uint32, error) { return syscall.SysctlUint32("net.inet.ip.forwarding") }

// report prints a sign, a name and a value in columns. Hints follow in lines of their own, so a command can be copied.
type report struct {
	ctx     context.Context
	out     *screen
	width   int
	healthy bool
}

func (r *report) row(color, sign, name, value string, hints []string) {
	if r.ctx.Err() != nil {
		return // an interrupted check proves nothing
	}
	text := fmt.Sprintf("  %s %-*s  %s", r.out.paint(color, sign), r.width, name, value)
	for _, hint := range hints {
		text += "\n      " + hint
	}
	fmt.Fprintln(r.out, text)
}

func (r *report) good(name, value string)                 { r.row(green, "✓", name, value, nil) }
func (r *report) odd(name, value string, hints ...string) { r.row(yellow, "!", name, value, hints) }
func (r *report) bad(name, value string, hints ...string) {
	r.healthy = false
	r.row(red, "✗", name, value, hints)
}

// doctor only reads. It returns false when something is missing to run a session or when the check was interrupted.
func (s session) doctor(ctx context.Context, home string) bool {
	r := &report{ctx: ctx, out: s.out, width: len("Apple container"), healthy: true}
	fmt.Fprintln(s.out, s.out.paint(bold, "Setup"))
	s.examine(ctx, home, r)
	if ctx.Err() != nil {
		s.out.warn("Stopped, the check is not complete.")
		return false
	}
	if r.healthy {
		fmt.Fprintln(s.out, "\n"+s.out.paint(green, "clonejail is ready."))
	} else {
		fmt.Fprintln(s.out, "\n"+s.out.paint(red, "clonejail is not ready. Fix the lines with ✗ first."))
	}
	return r.healthy
}

func (s session) examine(ctx context.Context, home string, r *report) {
	command := func(text string) string { return s.out.paint(cyan, text) }

	version, err := macOS()
	major, _ := strconv.Atoi(strings.Split(version, ".")[0])
	if err != nil || major < 26 || runtime.GOARCH != "arm64" {
		r.bad("macOS", fmt.Sprintf("%q on %s", version, runtime.GOARCH), "macOS 26 or later on Apple silicon is required.")
	} else {
		r.good("macOS", version+" on Apple silicon")
	}

	state := s.state
	if rest, ok := strings.CutPrefix(state, home+"/"); ok {
		state = "~/" + rest
	}
	if info, err := os.Stat(s.state); errors.Is(err, os.ErrNotExist) {
		r.good("State directory", "created with the first session")
	} else if err != nil || !info.IsDir() || syscall.Access(s.state, 7) != nil {
		r.bad("State directory", "not usable: "+state)
	} else {
		r.good("State directory", state)
	}

	s.examineBrowsers(ctx, home, r)

	const skipped = "Image and sessions were not checked."
	switch err := s.available(ctx); {
	case errors.Is(err, errNotInstalled):
		r.bad("Apple container", "not installed", getContainer, skipped)
		return
	case errors.Is(err, errUnregistered):
		r.bad("Apple container", "not running", "Start it with: "+command("container system start"), skipped)
		return
	case err != nil:
		r.bad("Apple container", "state unknown", "Check it with: "+command("container system status"),
			"If it does not run, start it with: "+command("container system start"), skipped)
		return
	}
	r.good("Apple container", "running")
	// Off is the default of macOS, but the start of the service turns it on. IPv6 has its own value and can still work.
	if on, err := forwarding(); err != nil {
		r.odd("Network", fmt.Sprintf("Cannot check the forwarding of IPv4: %v", err))
	} else if on == 0 {
		r.odd("Network", "IPv4 of the VMs is not forwarded, so downloads can fail",
			"A VPN on the Mac can turn it off. Disconnect the VPN, then run: "+command("sudo sysctl -w net.inet.ip.forwarding=1"))
	} else {
		r.good("Network", "IPv4 of the VMs is forwarded")
	}
	if found, err := s.hasImage(ctx); err != nil {
		r.bad("Image", fmt.Sprintf("Cannot check the image: %v", err))
	} else {
		if found {
			r.good("Image", imageTag())
		} else {
			r.bad("Image", imageTag()+" is missing", "Build it with: "+command("clonejail update"))
		}
		s.examineImages(ctx, r, command)
	}

	entries, err := s.entries(ctx)
	if err != nil {
		r.bad("Sessions", fmt.Sprintf("Cannot read the sessions: %v", err))
		return
	}
	if len(entries) == 0 {
		return
	}
	fmt.Fprintln(s.out, "\n"+s.out.paint(bold, "Sessions"))
	for _, e := range entries {
		r.width = max(r.width, len(e.name))
	}
	for _, e := range entries {
		switch e.status {
		case active, saved:
			r.good(e.name, e.status)
		case interrupted, incomplete:
			r.odd(e.name, e.status, "Remove the leftovers with: "+command("clonejail clean"))
		default:
			r.odd(e.name, "unknown, "+e.problem, e.advice(command)...)
		}
	}
}

// examineImages only informs, so a problem is a warning.
func (s session) examineImages(ctx context.Context, r *report, command func(string) string) {
	images, err := s.images(ctx)
	if err != nil {
		r.odd("Images", fmt.Sprintf("Cannot check the images: %v", err))
		return
	}
	own := 0
	for name := range images {
		if ownImage.MatchString(name) {
			own++
		}
	}
	text := fmt.Sprintf("%d of clonejail", own)
	var hints []string
	old, unclear := s.oldImages(ctx)
	if len(old) > 0 {
		text += fmt.Sprintf(", %d old", len(old))
	}
	space, err := s.imageSpace(ctx)
	if err != nil {
		hints = append(hints, fmt.Sprintf("Cannot check the space of the images: %v", err))
	} else {
		text += ". All images of Apple container use " + readable(space)
	}
	if unclear != nil {
		hints = append(hints, strings.ReplaceAll(fmt.Sprintf("Old images were not checked: %v", unclear), "\n", "\n      "))
	}
	if len(old) > 0 {
		hints = append(hints, "Remove old images with: "+command("clonejail clean"))
	}
	if err != nil || unclear != nil {
		r.odd("Images", text, hints...)
	} else {
		r.row(green, "✓", "Images", text, hints)
	}
}

// examineBrowsers marks the browser that a session without --browser uses.
func (s session) examineBrowsers(ctx context.Context, home string, r *report) {
	variable := os.Getenv(browserVariable)
	chosen, valid := browserNamed(variable)
	reason := browserVariable
	installed := chosen.app == "" || chosen.installed(home)
	if variable == "" {
		var app string
		var supported bool
		chosen, app, supported = systemBrowser(ctx)
		// macOS knows applications in every directory, so its answer needs no check.
		installed = supported || chosen.installed(home)
		switch {
		case supported:
			reason = "macOS default"
		case app != "":
			reason = "because " + app + " is not supported"
		default:
			reason = "because the macOS default is unknown"
		}
	}
	var names, found []string
	for _, b := range browsers {
		names = append(names, b.name)
		if b.name == chosen.name && installed {
			found = append(found, b.name+" ("+reason+")")
		} else if b.installed(home) {
			found = append(found, b.name)
		}
	}
	if len(found) == 0 {
		found = []string{"none found"}
	}
	list := strings.Join(found, ", ")
	switch {
	case variable != "" && !valid:
		r.bad("Browsers", list, fmt.Sprintf("%s is not valid: %q", browserVariable, variable), "Use one of: "+strings.Join(names, ", "))
	case !installed:
		r.odd("Browsers", list, chosen.app+" was not found in /Applications or ~/Applications, but it would be used ("+reason+").",
			"Choose another one with "+s.out.paint(cyan, "--browser NAME")+" or open the printed link in a private window.")
	default:
		r.good("Browsers", list)
	}
}

// quoted makes one word for a shell, because the home directory can contain a space.
func quoted(path string) string { return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'" }

func (e entry) advice(command func(string) string) []string {
	if e.owner == "" {
		return []string{"Inspect it with: " + command("container inspect") + ", " + command("container volume inspect")}
	}
	lines := []string{"clonejail does not touch it. To delete it with its code, check ownership first, then run in this order:"}
	if len(e.roles) > 0 {
		for _, line := range strings.Split(e.manual(e.roles...), "\n") {
			lines = append(lines, command(line))
		}
	}
	if _, err := os.Lstat(e.file()); err == nil {
		lines = append(lines, command("rm "+quoted(e.file())))
	}
	return lines
}
