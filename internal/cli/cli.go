// Package cli contains the whole program.
package cli

import (
	"fmt"
	"io"
	"runtime/debug"
)

const usage = `clonejail - run code you do not trust in a disposable VM

This version is under construction and cannot run anything yet.

Usage
  clonejail help        Show this help (also -h and --help)
  clonejail --version   Show the version
`

// Run returns the exit status: 0 for success, 2 for wrong arguments.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"help"}
	}
	var text string
	switch args[0] {
	case "help", "-h", "--help":
		text = usage
	case "--version":
		text = "clonejail " + version() + "\n"
	default:
		return misuse(stderr, "Unknown command or option", args[0])
	}
	if len(args) > 1 {
		return misuse(stderr, "Unexpected argument", args[1])
	}
	fmt.Fprint(stdout, text)
	return 0
}

// misuse quotes the argument, so that it cannot send control characters to the terminal.
func misuse(stderr io.Writer, problem, arg string) int {
	fmt.Fprintf(stderr, "%s: %q\n  clonejail help\n", problem, arg)
	return 2
}

// version returns what Go recorded in the build: the Git tag, or a commit after the last one.
func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "unknown"
}
