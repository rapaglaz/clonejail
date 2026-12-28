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

// Setup returns the file of the configuration, the line for it and a note, for a shell that has a script.
func Setup(shell string) (file, line, note string) {
	line = `eval "$(clonejail completion ` + shell + `)"`
	switch shell {
	case "fish":
		return "~/.config/fish/config.fish", "clonejail completion fish | source", `After "mise run install" this is not needed.`
	case "zsh":
		return "~/.zshrc", line, `It must also come after compinit. Without a framework like Oh My Zsh, add this line before it,
unless ~/.zshrc has it already:

  autoload -Uz compinit && compinit
`
	default:
		return "~/.bashrc", line, `If ~/.bash_profile does not load ~/.bashrc, add the line to ~/.bash_profile instead. A new terminal of macOS
reads only that file.`
	}
}
