# clonejail

Open a public Git repository in a disposable Apple VM with VS Code in the browser.
This is a personal tool for inspecting unfamiliar code. See the [security model](#security-model) before use.

**Ctrl+C deletes the VM and then asks whether to delete the code too.** Only the answer `y` deletes it.
A saved session can be opened again in a new VM. Closing the browser leaves the session running.

## Install

Use an Apple silicon Mac with macOS 26 or later and [Apple container](https://github.com/apple/container). clonejail is tested
with version 1.8.0 of Apple container, not with other versions. Automatic opening of the editor requires Google Chrome,
Google Chrome Beta, Firefox or Firefox Developer Edition.

Install it with [mise](https://mise.jdx.dev/), and update it later with `mise upgrade`:

```sh
mise use -g github:rapaglaz/clonejail
```

Or download the program of the latest [release](https://github.com/rapaglaz/clonejail/releases):

```sh
curl -fL --create-dirs -o ~/.local/bin/clonejail.new https://github.com/rapaglaz/clonejail/releases/latest/download/clonejail &&
  chmod +x ~/.local/bin/clonejail.new &&
  mv -f ~/.local/bin/clonejail.new ~/.local/bin/clonejail
```

The old program is replaced only after a complete download.
Do not download it with a browser. macOS can block it then, because it is not notarized by Apple.
With the [GitHub CLI](https://cli.github.com) you can check that the file comes from the release:

```sh
gh release verify-asset --repo rapaglaz/clonejail ~/.local/bin/clonejail
```

Or build it from the source with mise:

```sh
git clone https://github.com/rapaglaz/clonejail
cd clonejail
mise run install
```

This also installs the completions for bash, zsh and fish. After the other installations, `clonejail completion fish`
(or `zsh`, `bash`) shows the line for the configuration of your shell, see [Shell completions](docs/usage.md#shell-completions).

To run from the checkout without installation, use `mise run build` and `./dist/clonejail`.

## Run

```sh
~/.local/bin/clonejail https://github.com/octocat/Hello-World
```

clonejail starts the service of Apple container if it is stopped, for example after a restart of the Mac. The first start
downloads about 700 MB for Apple container, a Linux kernel and a base file system, if they are missing.
The service keeps running after the session, because it needs very little memory and processor time without containers.
To stop it yourself, use `container system stop`. This also stops the containers of other programs.

The examples below use `clonejail` without the path, so `~/.local/bin` must be in `PATH`. An installation with mise needs `mise activate` or its shims instead.

Before each image build, read the [VS Code Server license](https://code.visualstudio.com/license/server).
Enter or `y` accepts it, `n` or Ctrl+C refuses it. Without a terminal the answer is always no. The build downloads the server from Microsoft. The answer is never saved.
The image stays on the Mac and is reused until its input files change or you run `clonejail update`. Do not publish it.

Use a plain HTTPS URL without credentials, a query or a fragment. The repository can be on any public server, for example GitHub,
GitLab, Codeberg or Bitbucket. Private repositories are unsupported, and Git then reports `could not read Username`.

To inspect a pull or merge request of GitHub, GitLab, Codeberg or another Forgejo server before a review, use its link,
also when it comes from a fork:

```sh
clonejail https://github.com/owner/project/pull/42
clonejail https://gitlab.com/owner/project/-/merge_requests/42
clonejail https://codeberg.org/owner/project/pulls/42
```

The download VM clones the repository and installs dependencies with pnpm, npm or Bun, without installation scripts.
To read the code without its dependencies, add `--no-install`.

Start your application in the terminal of the web editor on port 4200, or choose another one with `--port`.
Open the printed application link in the same private window. The printed link of the editor contains a token, so keep it private.

[Usage](docs/usage.md) describes pull requests, dependencies, native modules, ports and browsers in detail.

## Sessions

| Command | Effect |
| --- | --- |
| `clonejail <url> [--port N] [--browser NAME] [--no-install]` | Download a repository, a pull or merge request into a new session, for example `hello-world-k3fq` or `hello-world-pr-42-k3fq` |
| `clonejail open <name> [--port N] [--browser NAME]` | Open the saved code in a new VM. `reopen` is the same command |
| `clonejail list` | Show the name, state, port and URL of all sessions. `ls` is the same command |
| `clonejail clean` | Show leftovers and old images, ask once and remove them. Saved code is kept |
| `clonejail clean --all` | Remove all other images of clonejail too, also the current one. The next session then needs a new build |
| `clonejail purge <name>` | Delete a session that is not in use, with its code, after a question |
| `clonejail purge --all` | Show all sessions, ask once and delete them with their code. Sessions in use or in an unknown state are skipped |
| `clonejail images` | Show all images of clonejail with the date of their build and their size. It removes nothing |
| `clonejail update` | Build the image again without a cache. Saved sessions use it from the next `open` |
| `clonejail completion bash\|zsh\|fish` | Show how to install the [completion](docs/usage.md#shell-completions) for this shell |
| `clonejail doctor` | Check the setup, the images with their space and the sessions. It changes nothing |
| `clonejail --help` | Show all commands and options. After a command, `--help` shows its parameters. `-h` is the same option |
| `clonejail --version` | Show the version of clonejail |

Keep clonejail in its own terminal tab, not in the background. The process forwards the ports and asks about the code.

After Ctrl+C only the answer `y` deletes the code. [Saved sessions](docs/usage.md#saved-sessions) describes what is saved,
the states of a session and what to do after a crash.

## Security model

Treat the repository, its dependencies and configuration as hostile. Trust the Mac, Apple container,
the local image, the tools in it and other processes of your account.

- A first VM downloads the code and the dependencies. It has public network access, but runs no installation scripts.
- A second VM without a network runs the editor and your commands. No Mac directory, SSH agent or host credentials
  are passed into it. A probe checks the isolation before the editor opens.

[Security](docs/security.md) describes the model in full, and [Guarantees](docs/guarantees.md) what the tests verify.
Report a vulnerability as described in [SECURITY.md](SECURITY.md).

## Known limits

- A vulnerability in the hypervisor, VM kernel, container runtime, image or browser can break isolation.
- The browser runs on the Mac and has network access. Pages can send data out or try to reach local services.
  Close other private windows before use. Avoid concurrent sessions and close all private windows afterwards.
- Do not sign in to the editor or paste credentials into it. Treat copied files as untrusted.
- Each session can use up to 20 GB on the Mac.
- Unsaved changes in the browser are lost at Ctrl+C. Save the files first.

Read [all known limits](docs/security.md#known-limits) before use.

## Uninstall

Delete the code of all sessions first, then all images of clonejail. Both commands ask once. `purge` skips sessions in use or in an unknown state,
so check that the list of sessions is empty:

```sh
clonejail purge --all
clonejail clean --all
clonejail list
```

If `clean` kept an image, it printed the reason. Only when no session is left, delete the program, the completions and the state files:

```sh
rm -f ~/.local/bin/clonejail
rm -f ~/.local/share/bash-completion/completions/clonejail
rm -f ~/.local/share/zsh/site-functions/_clonejail ~/.local/share/fish/vendor_completions.d/clonejail.fish
rm -f ~/.config/fish/completions/clonejail.fish
rm -rf ~/.local/state/clonejail
```

The build also leaves its base image `node`. `container image list` shows it. Delete it too if no other program uses it.

After an installation with mise, use `mise unuse -g github:rapaglaz/clonejail` to delete the program.
If you added a line for the completions to the configuration of your shell, remove it too.

## License

[MIT](LICENSE). The license covers only clonejail. The image contains software with licenses of its own.
clonejail is not affiliated with Microsoft or Apple.
