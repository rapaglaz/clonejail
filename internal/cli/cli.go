// Package cli runs sessions of Apple container. The VM is disposable, the code can be saved.
package cli

import (
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
)

const usage = `clonejail <https-url> [--port 4200]   Open a repository in a new session
clonejail open <name> [--port N]      Open a saved session in a new VM (also: reopen)
clonejail list                        Show all sessions (also: ls)
clonejail clean                       Remove leftovers, keep saved code
clonejail purge <name> | --all        Delete one session or all of them with the code
clonejail update                      Build the image again
clonejail doctor                      Check the setup, change nothing
clonejail help | version

Opens Google Chrome in incognito mode. Ctrl+C deletes the VM and asks about the code.
The start of a name is enough when only one session matches.
`

var (
	validURL  = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(:[0-9]+)?(/[A-Za-z0-9._~-]+)+/?$`)
	validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
)

// allSessions is not a valid name, so it cannot be confused with a session.
const allSessions = "--all"

func validPort(port string) bool {
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1024 && n <= 65535 && strconv.Itoa(n) == port
}

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"help"}
	}
	command, rest := args[0], args[1:]
	target, port := "", ""
	switch command {
	case "help", "-h", "--help", "version", "--version", "list", "ls", "update", "doctor":
	case "clean":
		if len(rest) == 1 && validName.MatchString(rest[0]) {
			fmt.Fprintf(stderr, "clean takes no name and keeps saved code. To delete this session with its code:\n  clonejail purge %s\n", rest[0])
			return 2
		}
	case "open", "reopen", "purge":
		if len(rest) == 0 {
			if command == "purge" {
				return misuse(stderr, "Missing name or --all after", command)
			}
			return misuse(stderr, "Missing name after", command)
		}
		target, rest = rest[0], rest[1:]
		if !validName.MatchString(target) && (command != "purge" || target != allSessions) {
			return misuse(stderr, "Invalid name", target)
		}
	default:
		if !validURL.MatchString(command) {
			return misuse(stderr, "Unknown command or option", command)
		}
		command, target, port = "", command, "4200"
	}
	if takesPort := command == "" || command == "open" || command == "reopen"; takesPort && len(rest) == 2 && rest[0] == "--port" {
		if port = rest[1]; !validPort(port) {
			return misuse(stderr, "Invalid port", port)
		}
	} else if len(rest) > 0 {
		return misuse(stderr, "Unexpected argument", rest[0])
	}

	switch command {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version", "--version":
		version := "unknown"
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
			version = info.Main.Version
		}
		fmt.Fprintln(stdout, "clonejail", version)
		return 0
	}

	home, err := os.UserHomeDir()
	if err != nil {
		newScreen(stderr).fail("%v", err)
		return 1
	}
	s := session{
		state: filepath.Join(home, ".local", "state", "clonejail", "sessions"),
		token: rand.Text(), in: stdin, out: newScreen(stdout),
	}
	stop, release := watchSignals()
	defer release()
	switch command {
	case "list", "ls":
		err = s.list(stop.first)
	case "clean":
		err = s.clean(stop)
	case "purge":
		err = s.purge(stop, target)
	case "open", "reopen":
		err = s.reopen(stop, target, port)
	case "update":
		err = s.update(stop.first)
	case "doctor":
		if !s.doctor(stop.first, home) {
			return 1
		}
	default:
		s.owner, s.url, s.port = strings.ToLower(rand.Text()), target, port
		err = s.start(stop)
	}
	if err != nil {
		newScreen(stderr).fail("%v", err)
		return 1
	}
	return 0
}

func misuse(stderr io.Writer, problem, arg string) int {
	fmt.Fprintf(stderr, "%s: %q\n  clonejail help\n", problem, arg)
	return 2
}
