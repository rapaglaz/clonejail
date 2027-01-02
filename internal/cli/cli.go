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
  clonejail <https-url>     Open a repository, a pull or merge request in a new session
  clonejail open <name>     Open a saved session in a new VM

Sessions
  list                      Show all sessions
  clean [--all]             Remove leftovers and old images, keep saved code
  purge <name> | --all      Delete one session or all of them with the code

Setup
  doctor                    Check the setup, change nothing
  images                    Show the images of clonejail
  update                    Build the image again
  completion <shell>        Show how to install the completion for bash, zsh or fish
  help | version            Show this help or the version
  <command> --help          Show the parameters of one command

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

	// GitHub has no groups, so every other depth is a page like a branch or an issue, and Git cannot clone it.
	githubLink = regexp.MustCompile(`^https://(www\.)?(?i:github\.com)/`)
	githubRepo = regexp.MustCompile(`^https://[^/]+/[^/]+/[^/]+/?$`)
	gitlabLink = regexp.MustCompile(`^https://(www\.)?(?i:gitlab\.com)/`)
	// Git finds no ref for a pull request of Bitbucket.
	bitbucketPull = regexp.MustCompile(`^https://(www\.)?(?i:bitbucket\.org)/[^/]+/[^/]+/pull-requests([/?#]|$)`)

	// Links to a pull or merge request. "whole" matches one that can be opened: its tabs show the same code, but for one commit
	// or a range the session would show another revision. "any" matches every address below it, to refuse the others.
	// GitLab, Forgejo and Gitea run on many hosts, so only the form of the link tells them apart. A repository in a group
	// of GitLab can be called pulls, so "any" needs a number there. On gitlab.com even a number is the name of a repository.
	requests = []struct {
		on                         func(url string) bool
		whole, any                 *regexp.Regexp
		path, ref, branch, example string
	}{
		{githubLink.MatchString, regexp.MustCompile(`^(https://github\.com/[^/]+/[^/]+)/pull/([1-9][0-9]{0,9})(/(files|changes|commits|checks))?/?$`),
			regexp.MustCompile(`^https://[^/]+/[^/]+/[^/]+/pull(/|$)`),
			"/pull/", "refs/pull/", "pr-", "pull request, like https://github.com/owner/project/pull/42"},
		// Old links have no /-/. GitLab redirects them in a browser, but Git cannot clone them.
		{func(url string) bool { return !githubLink.MatchString(url) },
			regexp.MustCompile(`^(https://[^/]+(?:/[^/]+){2,})/-/merge_requests/([1-9][0-9]{0,9})(/(diffs|commits|pipelines))?/?$`),
			regexp.MustCompile(`^https://[^/]+/([^?#]+/-/merge_requests|[^/]+/[^?#]+/merge_requests/[0-9]+)([/?#]|$)`),
			"/-/merge_requests/", "refs/merge-requests/", "mr-", "merge request, like https://gitlab.com/owner/project/-/merge_requests/42"},
		{func(url string) bool { return !githubLink.MatchString(url) && !gitlabLink.MatchString(url) },
			regexp.MustCompile(`^(https://[^/]+/[^/]+/[^/]+)/pulls/([1-9][0-9]{0,9})(/(files|commits))?/?$`),
			regexp.MustCompile(`^https://[^/]+/[^/]+/[^/]+/pulls/[0-9]+([/?#]|$)`),
			"/pulls/", "refs/pull/", "pr-", "pull request, like https://codeberg.org/owner/project/pulls/42"},
	}

	// In the help, a line without a full stop is a heading, and two spaces end a command or an option.
	// A | separates two alternatives and [ ] mark an optional part. They are not typed, so they get no style.
	helpHeading     = regexp.MustCompile(`(?m)^\S.*[^.\n]$`)
	helpUsage       = regexp.MustCompile(`\nUsage\n(?:  \S+(?: \S+)*\n)+`) // without an explanation after the command
	helpSyntax      = regexp.MustCompile(`(?m)^  \S+(?: \S+)*  `)
	helpWord        = regexp.MustCompile(`[^\s|\[\]]+`)
	helpPlaceholder = regexp.MustCompile(`^(<.*>|[A-Z]+)$`)
)

// Other names of the commands. Everything after the first check knows only the main name.
var aliases = map[string]string{
	"-h": "help", "--help": "help", "--version": "version", "ls": "list", "reopen": "open", "completions": "completion",
}

// allSessions is not a valid name, so it cannot be confused with a session.
const allSessions = "--all"

// allImages lets clean remove the images that it keeps otherwise.
const allImages = "--all"

// origin is the source of a session. For a pull or merge request, ref is its code on the server and branch the local name.
type origin struct{ repo, link, ref, branch string }

// source splits the link of a pull or merge request. The new link has no tab.
func source(url string) origin {
	for _, r := range requests {
		if match := r.whole.FindStringSubmatch(url); match != nil && r.on(url) {
			repo, number := match[1], match[2]
			return origin{repo, repo + r.path + number, r.ref + number + "/head", r.branch + number}
		}
	}
	return origin{repo: url, link: url}
}

func validPort(port string) bool {
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1024 && n <= 65535 && strconv.Itoa(n) == port
}

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"help"}
	}
	if command, wanted := helpFor(args); wanted {
		text, ok := helps[command]
		if !ok {
			return misuse(stderr, "Unknown command or option", command)
		}
		return showHelp(stdout, text)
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
	command, rest := mainName(words[0]), words[1:]
	switch command {
	case "help":
		target = command
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			target, rest = mainName(rest[0]), rest[1:]
			if helps[target] == "" {
				return misuse(stderr, "Unknown command or option", target)
			}
		}
	case "version", "list", "images", "update", "doctor":
	case "clean":
		if len(rest) == 1 && validName.MatchString(rest[0]) {
			fmt.Fprintf(stderr, "clean takes no name and keeps saved code. To delete this session with its code:\n  clonejail purge %s\n", rest[0])
			return 2
		}
		if len(rest) > 0 && rest[0] == allImages {
			target, rest = rest[0], rest[1:]
		}
	case "open", "purge":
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
	case "completion":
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
		from := source(command)
		// A repository in a group can have the same form as a page, and then only the end .git tells them apart.
		// GitHub has no groups, and GitLab reserves /-/ for pages.
		link := strings.TrimSuffix(command, "/")
		unclear := validURL.MatchString(command) && !githubLink.MatchString(command) && !strings.Contains(command, "/-/")
		repository := unclear && strings.HasSuffix(link, ".git")
		// Before validURL, because a link to a comment has a fragment and needs the same hint.
		for _, r := range requests {
			if from.ref == "" && !repository && r.on(command) && r.any.MatchString(command) {
				status := misuse(stderr, "Use the link of the whole "+r.example+", and not", command)
				if unclear {
					fmt.Fprintf(stderr, "If it is a repository, add .git to its link:\n  clonejail %s.git\n", link)
				}
				return status
			}
		}
		if bitbucketPull.MatchString(command) {
			return misuse(stderr, "Pull requests of Bitbucket are not supported. Use the link of the repository, like https://bitbucket.org/owner/project, and not", command)
		}
		if from.ref == "" && githubLink.MatchString(command) && !githubRepo.MatchString(command) {
			return misuse(stderr, "Use the link of the repository, like https://github.com/owner/project, and not", command)
		}
		if !validURL.MatchString(command) {
			return misuse(stderr, "Unknown command or option", command)
		}
		command, target = "", from.link
		if port == "" {
			port = "4200"
		}
	}
	if first != "" && command != "" && command != "open" {
		return misuse(stderr, "Unexpected argument", first)
	}
	if seen["--no-install"] && command != "" {
		return misuse(stderr, "Unexpected argument", "--no-install")
	}
	if len(rest) > 0 {
		return misuse(stderr, "Unexpected argument", rest[0])
	}
	// Only these commands open a browser, so a wrong value must not stop the others.
	if name := os.Getenv(browserVariable); name != "" && chosen.name == "" && (command == "" || command == "open") {
		var ok bool
		if chosen, ok = browserNamed(name); !ok {
			return misuse(stderr, "Invalid browser in "+browserVariable, name)
		}
	}

	switch command {
	case "help":
		return showHelp(stdout, helps[target])
	case "version":
		version := "unknown"
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
			version = info.Main.Version
		}
		fmt.Fprintln(stdout, "clonejail", version)
		return 0
	case "completion":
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
		token: rand.Text(), browser: chosen, in: stdin, out: newScreen(stdout), messages: newScreen(withoutSignal(stderr)),
	}
	stop, release := watchSignals()
	defer release()
	switch command {
	case "list":
		err = s.list(stop.first)
	case "images":
		err = s.showImages(stop.first)
	case "clean":
		err = s.clean(stop, target == allImages)
	case "purge":
		err = s.purge(stop, target)
	case "open":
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

func showHelp(stdout io.Writer, text string) int {
	out := newScreen(stdout)
	fmt.Fprint(out, help(out, text))
	return 0
}

func help(out *screen, text string) string {
	word := func(text string) string {
		if helpPlaceholder.MatchString(text) {
			return out.paint(bold, text)
		}
		return out.paint(cyan, text)
	}
	syntax := func(text string) string { return helpWord.ReplaceAllStringFunc(text, word) }
	heading := func(text string) string { return out.paint(bold, text) }
	text = helpUsage.ReplaceAllStringFunc(text, func(lines string) string {
		const title = "\nUsage\n"
		return title + syntax(strings.TrimPrefix(lines, title))
	})
	return helpSyntax.ReplaceAllStringFunc(helpHeading.ReplaceAllStringFunc(text, heading), syntax)
}

func misuse(stderr io.Writer, problem, arg string) int {
	fmt.Fprintf(stderr, "%s: %q\n  clonejail help\n", problem, arg)
	return 2
}
