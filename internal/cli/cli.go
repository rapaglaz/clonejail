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

	"github.com/rapaglaz/clonejail/completions"
)

const usage = `Open a Git repository in a disposable VM, with VS Code in the browser.

Usage
  clonejail <https-url>     Open a repository or a GitHub pull request in a new session
  clonejail open <name>     Open a saved session in a new VM

Sessions
  list                      Show all sessions
  clean                     Remove leftovers, keep saved code
  purge <name> | --all      Delete one session or all of them with the code

Setup
  doctor                    Check the setup, change nothing
  update                    Build the image again
  completion <shell>        Show how to install the completion for bash, zsh or fish
  help | version            Show this help or the version

Options for <https-url> and open
  --port N                  Port of the application (new session: 4200)
  --browser NAME            chrome, chrome-beta, firefox, firefox-dev, none
  --no-install              Skip the dependencies, only for <https-url>

Examples
  clonejail https://github.com/owner/project --browser firefox
  clonejail https://github.com/owner/project/pull/42 --no-install
  clonejail open my-project --port 3000

Ctrl+C deletes the VM and asks about the code.
The start of a name is enough when only one session matches.
Without --browser, the editor opens in the browser of CLONEJAIL_BROWSER or in the default browser of macOS.
`

var (
	validURL  = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(:[0-9]+)?(/[A-Za-z0-9._~-]+)+/?$`)
	validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

	// Every address below a pull request. It is only used to refuse those that pullRequest does not match.
	pullLink = regexp.MustCompile(`^https://(www\.)?(?i:github\.com)/[^/]+/[^/]+/pull(/|$)`)
	// GitHub has no groups, so every other depth is a page like a branch or an issue, and Git cannot clone it.
	githubLink = regexp.MustCompile(`^https://(www\.)?(?i:github\.com)/`)
	githubRepo = regexp.MustCompile(`^https://[^/]+/[^/]+/[^/]+/?$`)
	// A whole pull request. Its tabs show the same code, but for one commit or a range the session would show another revision.
	pullRequest = regexp.MustCompile(`^(https://github\.com/[^/]+/[^/]+)/pull/([1-9][0-9]{0,9})(/(files|changes|commits|checks))?/?$`)

	// In the help, a line without a full stop is a heading, and two spaces end a command or an option.
	// A | separates two alternatives and is not typed, so it is not a word and gets no style.
	helpHeading     = regexp.MustCompile(`(?m)^\S.*[^.\n]$`)
	helpSyntax      = regexp.MustCompile(`(?m)^  \S+(?: \S+)*  `)
	helpWord        = regexp.MustCompile(`[^\s|]+`)
	helpPlaceholder = regexp.MustCompile(`^(<.*>|[A-Z]+)$`)
)

// allSessions is not a valid name, so it cannot be confused with a session.
const allSessions = "--all"

// source splits the link of a pull request into the repository and the number. For a repository the number is empty.
func source(url string) (repo, number string) {
	if match := pullRequest.FindStringSubmatch(url); match != nil {
		return match[1], match[2]
	}
	return url, ""
}

func validPort(port string) bool {
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1024 && n <= 65535 && strconv.Itoa(n) == port
}

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"help"}
	}
	// The options can be anywhere, so they are taken out before the command is read.
	var words []string
	target, port, chosen := "", "", browser{}
	first, seen := "", map[string]bool{}
	for i := 0; i < len(args); i++ {
		option := args[i]
		if option != "--port" && option != "--browser" && option != "--no-install" {
			words = append(words, option)
			continue
		}
		if seen[option] {
			return misuse(stderr, "Repeated option", option)
		}
		seen[option] = true
		if first == "" {
			first = option
		}
		if option == "--no-install" {
			continue
		}
		if i++; i == len(args) {
			return misuse(stderr, "Missing value after", option)
		}
		value := args[i]
		if option == "--port" {
			if port = value; !validPort(port) {
				return misuse(stderr, "Invalid port", port)
			}
			continue
		}
		var ok bool
		if chosen, ok = browserNamed(value); !ok {
			return misuse(stderr, "Invalid browser", value)
		}
	}
	if len(words) == 0 {
		return misuse(stderr, "Missing URL or command after", args[len(args)-1])
	}
	command, rest := words[0], words[1:]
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
	case "completion", "completions":
		// One command in each line, because a shell would run "bash|zsh|fish" as a pipe
		const known = "%s: %q\n  clonejail completion bash\n  clonejail completion zsh\n  clonejail completion fish\n"
		if len(rest) == 0 {
			fmt.Fprintf(stderr, known, "Missing shell after", command)
			return 2
		}
		target, rest = rest[0], rest[1:]
		if _, ok := completions.Script(target); !ok {
			fmt.Fprintf(stderr, known, "Invalid shell", target)
			return 2
		}
	default:
		repo, number := source(command)
		// Before validURL, because a link to a comment has a fragment and needs the same hint.
		if number == "" && pullLink.MatchString(command) {
			return misuse(stderr, "Use the link of the whole pull request, like https://github.com/owner/project/pull/42, and not", command)
		}
		if number == "" && githubLink.MatchString(command) && !githubRepo.MatchString(command) {
			return misuse(stderr, "Use the link of the repository, like https://github.com/owner/project, and not", command)
		}
		if !validURL.MatchString(command) {
			return misuse(stderr, "Unknown command or option", command)
		}
		if number != "" {
			command = repo + "/pull/" + number
		}
		command, target = "", command
		if port == "" {
			port = "4200"
		}
	}
	if first != "" && command != "" && command != "open" && command != "reopen" {
		return misuse(stderr, "Unexpected argument", first)
	}
	if seen["--no-install"] && command != "" {
		return misuse(stderr, "Unexpected argument", "--no-install")
	}
	if len(rest) > 0 {
		return misuse(stderr, "Unexpected argument", rest[0])
	}
	// Only these commands open a browser, so a wrong value must not stop the others.
	if name := os.Getenv(browserVariable); name != "" && chosen.name == "" && (command == "" || command == "open" || command == "reopen") {
		var ok bool
		if chosen, ok = browserNamed(name); !ok {
			return misuse(stderr, "Invalid browser in "+browserVariable, name)
		}
	}

	switch command {
	case "help", "-h", "--help":
		out := newScreen(stdout)
		fmt.Fprint(out, help(out))
		return 0
	case "version", "--version":
		version := "unknown"
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
			version = info.Main.Version
		}
		fmt.Fprintln(stdout, "clonejail", version)
		return 0
	case "completion", "completions":
		// Only a person looks at a terminal. A shell or a file gets the script.
		if out := newScreen(stdout); out.tty {
			completionSetup(out, target)
			return 0
		}
		script, _ := completions.Script(target)
		fmt.Fprint(stdout, script)
		return 0
	}

	home, err := os.UserHomeDir()
	if err != nil {
		newScreen(stderr).fail("%v", err)
		return 1
	}
	s := session{
		state: filepath.Join(home, ".local", "state", "clonejail", "sessions"),
		token: rand.Text(), browser: chosen, in: stdin, out: newScreen(stdout),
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
		s.owner, s.url, s.port, s.noInstall = strings.ToLower(rand.Text()), target, port, seen["--no-install"]
		err = s.start(stop)
	}
	if err != nil {
		newScreen(stderr).fail("%v", err)
		return 1
	}
	return 0
}

func completionSetup(out *screen, shell string) {
	file, line, note := completions.Setup(shell)
	fmt.Fprintf(out, `Add this line to %s, after the lines that put clonejail into PATH:

  %s

%sThen open a new terminal.
To see the script: clonejail completion %s | cat
`, file, out.paint(cyan, line), note, shell)
}

func help(out *screen) string {
	word := func(text string) string {
		if helpPlaceholder.MatchString(text) {
			return out.paint(bold, text)
		}
		return out.paint(cyan, text)
	}
	syntax := func(text string) string { return helpWord.ReplaceAllStringFunc(text, word) }
	heading := func(text string) string { return out.paint(bold, text) }
	return helpSyntax.ReplaceAllStringFunc(helpHeading.ReplaceAllStringFunc(usage, heading), syntax)
}

func misuse(stderr io.Writer, problem, arg string) int {
	fmt.Fprintf(stderr, "%s: %q\n  clonejail help\n", problem, arg)
	return 2
}
