// Package completions holds the scripts that "clonejail completion" prints. The program contains them, so they fit its version.
package completions

import "embed"

//go:embed clonejail.bash clonejail.fish clonejail.zsh
var files embed.FS

// Script returns the completion for bash, zsh or fish.
func Script(shell string) (string, bool) {
	script, err := files.ReadFile("clonejail." + shell)
	return string(script), err == nil
}
