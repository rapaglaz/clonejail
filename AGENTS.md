# Instructions for AI coding agents

Read docs/security.md and docs/guarantees.md first. A repository and its dependencies are hostile.

## Commands

- `mise run check` builds the CLI, runs gofmt, go vet, shellcheck, shfmt and tests with fake commands under the race detector.
- `mise run isolation` checks real Apple VMs. It requires the existing image for this checkout. Run it after changes
  to the image, VM options, forwarding or cleanup. If the image is missing, ask the owner to run the CLI first.
- `mise run fmt` formats Go and shell files.
- `mise run release:prepare` tests the image and opens the pull request of a release. The merge of it publishes the version.
  Run it only when the owner asks for that release. The title of a squashed pull request becomes the line in the changelog.
- `mise run install` replaces `~/.local/bin/clonejail` and the completions of zsh and fish. Run it only on request.

## Scope

- Keep the program small enough for one person to review. Describe a concrete failure before adding a protection.
- Use only the Go standard library and Apple container. Keep main.go as the entry point to internal/cli.
- The features are complete. Do not add commands, options, another engine, a database or a background process.
- The volume in Apple container is the record of a session. One state file per session in
  `~/.local/state/clonejail/sessions` adds one byte (`C` creating, `R` ready) and the lock.
- Change a guarantee only with the owner's agreement. Add a test that fails without the protection and identify
  whether it uses a fake or a real VM in docs/guarantees.md.
  The skill `prove-guarantee` describes how to check this.
- Use English for names, comments and Conventional Commits.

## Sessions

- Only a new session creates a state file, with `O_EXCL`. Every other command opens it without `O_CREATE`.
- `R` overwrites `C` in place. A rename would replace the file that holds the lock.
- Save `C` before the volume exists and `R` before the editor VM starts. Check the error of the write and of `Sync`.
  `open` writes `R` again, because an `R` that was read is not proof that it is on the disk.
- Take the lock, check that the path is still the same file, then read the byte and a new Apple list. Only then decide.
- Never delete the volume of a session with `R`, except after `y` at Ctrl+C or in `purge`. `clean` never does it.
  Never delete the volume of a session with an unknown state.
- Remove the state file last, under the lock, when lists confirm that the containers and the volume are gone.

## Boundaries

- Never accept the VS Code Server license for the owner or publish the image. CI must never build the image.
  Enter accepts the license, but only in a terminal.
- Start the Apple service only when its status is `unregistered`, never from `doctor` or from `list` without a terminal.
  Never stop it, because this also stops foreign containers. Preserve a builder that was running before the build.
- All Apple commands go through session.container. Give each a limit and separate its process group from the terminal.
- Check names, resource types, owners and roles. Confirm removals by listing. Failure of a list means unknown.
  Keep the volume until the removal of both containers is confirmed. Cleanup has its own deadline.
- Run Git and the package manager only after the guard drops privileges. Never run repository scripts with a network.
- Keep the editor VM offline with all capabilities dropped. Never mount a host directory or pass an agent.
- Open only loopback ports and only after the startup probe succeeds. Unknown results must stop startup.
- Write VM output only through vmLog, which filters it, adds the prefix and removes the token.
  Keep tokens out of process arguments.
