package cli

import "strings"

// helps has a text for each command. A sentence needs its full stop, because a line without one is a heading.
var helps = map[string]string{
	"help": usage,

	"open": `Open the saved code of a session in a new VM.

Usage
  clonejail open <name> [--port N] [--browser NAME]

Parameters
  <name>            Session from "clonejail list". The start of the name is enough when only one session matches
  --port N          Port of the application, 1024 to 65535. Default: the port of the first run
  --browser NAME    chrome, chrome-beta, firefox, firefox-dev or none, only for this run.
                    With none, clonejail only prints the link.
                    Default: CLONEJAIL_BROWSER, then the default browser of macOS

Example
  clonejail open my-project --port 3000

A session that is in use, incomplete or unknown cannot be opened.
"clonejail reopen" is the same command.
`,

	"list": `Show the name, state, port and URL of all sessions.

Usage
  clonejail list

States
  active         Another clonejail uses it
  saved          Code without a VM, "clonejail open" opens it
  interrupted    Saved code, but a VM is left. "clonejail open" works, "clonejail clean" removes the VM
  incomplete     The download or the deletion did not finish, "clonejail clean" removes the rest
  unknown        The state cannot be trusted, "clonejail doctor" prints the reason

It has no parameters.
"clonejail ls" is the same command.
`,

	"clean": `Remove leftovers of sessions and old images of clonejail. Saved code is kept.

Usage
  clonejail clean [--all]

Parameters
  --all     All images of clonejail, also the current one and those that were built later.
            Then "clonejail open" and new sessions need a new build and your consent to the license

It shows what it removes and asks once. Only the answer y removes something.
The size of an image is the packed one. With its unpacked copy it needs more space on the disk.
An image is old when it was built before the current one and no container uses it.
An image that a container uses or that has a second tag always stays. The current one also stays while a session is active.
To delete a session with its code, use "clonejail purge".
`,

	"purge": `Delete one session or all of them with the code.

Usage
  clonejail purge <name>
  clonejail purge --all

Parameters
  <name>    Session from "clonejail list". The start of the name is enough when only one session matches
  --all     All sessions, but not those that are in use or in an unknown state

It shows what it deletes and asks once. Only the answer y deletes something.
`,

	"doctor": `Check macOS, the browsers, Apple container, the image and the sessions. It changes nothing.

Usage
  clonejail doctor

It also shows the number of images and the space that all images of Apple container use.
The status is 1 when something is missing to run a session.
It has no parameters.
`,

	"images": `Show all images of clonejail with the date of their build and their size. It removes nothing.

Usage
  clonejail images

Notes
  current image    Sessions of this version of clonejail use it
  built earlier    "clonejail clean" removes it, unless a container uses it or it has a second tag
  built later      It can belong to another version, only "clonejail clean --all" removes it

The size is the packed one. With its unpacked copy an image needs more space on the disk.
It has no parameters.
`,

	"update": `Build the image again, without a cache and with a new base image.

Usage
  clonejail update

It asks for your consent to the license of VS Code Server first.
Saved sessions use the new image from the next open.
It has no parameters.
`,

	"completion": `Show how to install the completion for a shell.

Usage
  clonejail completion <shell>

Parameters
  <shell>    bash, zsh or fish

Example
  clonejail completion zsh

In a terminal it shows the line for the configuration of the shell.
When the output goes to a file or to another program, it prints the script.
"clonejail completions" is the same command.
`,

	"version": `Show the version of clonejail.

Usage
  clonejail version

It has no parameters.
"clonejail --version" is the same command.
`,
}

// helpFor returns the command whose help is wanted, and "help" for the general one. A help option wins over all other words, also over
// wrong ones, so that "purge x --help" never deletes something.
func helpFor(args []string) (command string, wanted bool) {
	isHelp := func(arg string) bool { return arg == "--help" || arg == "-h" }
	var words []string
	for i := 0; i < len(args); i++ {
		switch {
		case isHelp(args[i]):
			wanted = true
		case args[i] == "--port" || args[i] == "--browser":
			if i+1 < len(args) && !isHelp(args[i+1]) {
				i++ // the value is no command
			}
		case args[i] == "--no-install" || len(words) == 0 && strings.HasPrefix(args[i], "-") && mainName(args[i]) == args[i]:
			// An option before the command, known or not
		default:
			words = append(words, args[i])
		}
	}
	if len(words) > 1 && words[0] == "help" {
		words = words[1:]
	}
	if len(words) == 0 || strings.HasPrefix(words[0], "https://") {
		return "help", wanted // a URL has no command, and the general help describes its options
	}
	return mainName(words[0]), wanted
}

func mainName(command string) string {
	if name, ok := aliases[command]; ok {
		return name
	}
	return command
}
