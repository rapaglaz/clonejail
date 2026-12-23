# clonejail

Run repositories you do not trust in a disposable VM on macOS, with VS Code in your browser.

> [!WARNING]
> **Under construction, do not use it.** The program only shows its help and version. Nothing described below protects
> you yet: [docs/guarantees.md](docs/guarantees.md) shows what works.

It is meant for the take-home task of an unknown recruiter or the pull request with a strange dependency.
`npm install` alone can run code that reads your SSH keys. In clonejail that code should find an empty machine.

You will need a Mac with Apple silicon, macOS 26 or later and [Apple container](https://github.com/apple/container).

## Planned commands

| Command | What it will do |
| --- | --- |
| `run <url\|name>` | Download the code if needed, start the VM and open the editor |
| `list` | Show all repositories and their state |
| `check <name>` | Verify the isolation again |
| `stop <name>` | Stop the VM and keep the code |
| `kill <name>` | Delete the VM and the code |
| `update` | Rebuild the image with current versions |

## Security model

This is the goal, not the current state.

Hostile are the source code, the dependencies and every configuration file of the repository. They must not reach files,
credentials or networks of the Mac, or another repository.

- **One VM per repository**, on its own volume. No directory, agent or variable of the Mac is passed to it.
- **Downloading and running are separate.** The download has a network without private ranges, and runs no code of the
  repository. The code then runs in a second VM without a network interface.
- **Two Unix sockets lead out of the VM:** the editor and one port of the application. On the Mac they are reachable only
  at `127.0.0.1`.
- **The isolation is verified** before the editor opens, at the start and at every reopening. No answer is not a yes.
- **No answer is not "stopped" either.** When Apple container does not confirm that a VM is gone, clonejail says that it may
  still be running.

## Known limits

- A vulnerability in the hypervisor of macOS, the kernel of the VM, Apple container or the browser can break the isolation.
- The browser runs on the Mac and has a network. A page of the VM can send data out through it, and can try to reach
  `localhost` and the LAN like any web page.
- Signing in to GitHub or Settings Sync in that editor gives untrusted code the token.
- During the download Git, npm and pnpm parse hostile files with a public network.
- After untrusted code ran, the VM can lie about itself. Only the answer of Apple container counts then.
- Anything you copy out of the VM is still untrusted.
- One command at a time works with a repository. `stop` and `kill` take away its containers even then, but fail and ask you
  to interrupt the other command, because it could still start a VM.
- clonejail neither starts nor stops the service of Apple container.

## License

[MIT](LICENSE)
