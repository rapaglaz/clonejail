# Instructions for AI coding agents

clonejail opens hostile repositories in disposable Apple container VMs.
Read docs/security.md before a change to isolation, and docs/guarantees.md before a change of behaviour or tests.

## Commands

- `mise run check`: static checks and tests with fake commands. Run it before you report a code change as done.
- `mise run isolation`: tests in real VMs. Run it after changes to the image, VM options, forwarding or cleanup.
  If the image is missing, ask the owner to build it.
- Run `mise run install` and `mise run release:prepare` only when the owner asks for it.

## Changes

- Use only the Go standard library and Apple container.
- Describe a concrete failure before adding a protection.
- Change a guarantee only with the owner's agreement. Prove its test with the skill `prove-guarantee`.

## Sessions

- Overwrite the byte of the state file in place. A rename would replace the file that holds the lock.
- Decide only under the lock, from the byte and a new Apple list. A failed list means unknown, never empty.
- Delete the volume of a saved session (`R`) only after `y` at Ctrl+C or in `purge`, and never in an unknown state.
- Remove the containers first, then the volume, the state file last. Confirm each removal with a new list.

## Boundaries

- Never accept the VS Code Server license for the owner, build the image in CI or publish it.
- Never stop the Apple service or a builder that was already running, because other programs can use them.
  Never start the service from `doctor` or from `list` without a terminal.
- Run Git and package managers only after the guard drops privileges. Never run repository scripts with a network.
- Keep the editor VM offline, without capabilities, host directories or an SSH agent.
- Open only loopback ports, and only after the startup probe succeeds.
- Write VM output only through `vmLog`. Keep tokens out of process arguments.
