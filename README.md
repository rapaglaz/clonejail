# clonejail

Open a public Git repository in a disposable Apple VM with VS Code in the browser.
This is a personal tool for inspecting unfamiliar code. See the [security model](#security-model) before use.

**Ctrl+C deletes the VM and then asks whether to delete the code too.** Only the answer `y` deletes it.
A saved session can be opened again in a new VM. Closing the browser leaves the session running.

## Install

Use an Apple silicon Mac with macOS 26 or later and [Apple container](https://github.com/apple/container). clonejail is tested
with version 1.8.0 of Apple container, not with other versions. Automatic opening of the editor requires Google Chrome,
Google Chrome Beta, Firefox or Firefox Developer Edition.

Download the program of the latest [release](https://github.com/rapaglaz/clonejail/releases):

```sh
mkdir -p ~/.local/bin
curl -fL -o ~/.local/bin/clonejail.new https://github.com/rapaglaz/clonejail/releases/latest/download/clonejail
chmod +x ~/.local/bin/clonejail.new
mv -f ~/.local/bin/clonejail.new ~/.local/bin/clonejail
```

Do not download it with a browser. macOS can block it then, because it is not notarized by Apple.
With the [GitHub CLI](https://cli.github.com) you can check that the file comes from the release:

```sh
gh release verify-asset --repo rapaglaz/clonejail ~/.local/bin/clonejail
```

Or build it from the source with [mise](https://mise.jdx.dev/):

```sh
git clone https://github.com/rapaglaz/clonejail
cd clonejail
mise run install
```

`mise run install` also installs the completions for zsh and fish into `~/.local/share`. They work in a new terminal.
For zsh, `~/.local/share/zsh/site-functions` must be in `fpath` before `compinit`. The completions offer the names of the sessions.
To run from the checkout without installation, use `mise run build` and `./dist/clonejail`.

## Run

```sh
container system start
~/.local/bin/clonejail https://github.com/octocat/Hello-World
```

Start the service only if it is stopped. clonejail leaves the service running.
The examples below use `clonejail` without the path, so `~/.local/bin` must be in `PATH`.

Before each image build, read the [VS Code Server license](https://code.visualstudio.com/license/server).
Enter or `y` accepts it, `n` or Ctrl+C refuses it. Without a terminal the answer is always no. The build downloads the server from Microsoft. The answer is never saved.
The image stays on the Mac and is reused until its input files change or you run `clonejail update`. Do not publish it.

Use a plain HTTPS URL without credentials, a query or a fragment. Private repositories are unsupported.

To inspect a pull request of GitHub before a review, use its link, also when it comes from a fork:

```sh
clonejail https://github.com/owner/project/pull/42
```

The session has the code of the pull request on the branch `pr-42`, and the dependencies are installed from its lockfile. The link
of the tabs `files`, `changes`, `commits` and `checks` works too, but a link to one commit or to a comment is refused. The code is the state at the
time of the download. In the terminal of the editor, show the changes of a pull request to the default branch with:

```sh
git diff origin/HEAD...
```

The download VM clones the repository and installs dependencies with pnpm, npm or Bun.
It checks for `pnpm-lock.yaml` first, then `package-lock.json` or `npm-shrinkwrap.json`, then `bun.lock` or `bun.lockb`.
With only `yarn.lock` it skips installation. Without a lockfile, a `packageManager` value starting with `bun@`
in `package.json` selects Bun. The version comes from the image.
During the download Bun ignores the project's `bunfig.toml` and `.env` files, so a private registry or `minimumReleaseAge` there
has no effect. It always creates a flat `node_modules`, also if the project uses the isolated linker.
In the offline editor you can use `bun run` and `bun test` with the project's configuration. Do not run `bun install` there:
it can replace the flat `node_modules` and then fail, because the cache of Bun stayed in the deleted download VM.
Installation scripts did not run, so native modules are not compiled. Compile one in the editor, also in a Bun project, with
`npm rebuild <package> --ignore-scripts=false`. It fails for a package that does not support the Node.js or Python of the image.
Add `--force` if `devEngines` in `package.json` requires Bun.
If the installation fails, for example because of a private package, the code is kept and a line with `CLONEJAIL_SKIPPED`
is printed. `open` does not repeat the installation. Download the repository again when the cause is gone.

The clone contains all branches and tags, so `git switch develop` or `git switch --detach v2.4.0` works in the offline editor.
`node_modules` still belongs to the revision that was downloaded.

To read the code without its dependencies, skip the installation. Then only Git reads the hostile files while the VM has a network,
and a big project is ready sooner:

```sh
clonejail https://github.com/owner/project --no-install
```

The dependencies cannot be added to this session later, because the editor VM has no network. Download the repository again without the option.

```sh
clonejail https://github.com/owner/project --port 3000
```

The port defaults to 4200, the port of `ng serve`, and accepts values from 1024 to 65535.
Start your application on that port in the terminal of the web editor. If a program on the Mac already uses the port,
clonejail takes another free port on the Mac, and the application keeps its port in the VM. Open the printed application link
in the same private window. The editor uses a separate local port. Its printed link contains a token, so keep it private.

```sh
clonejail https://github.com/owner/project --browser firefox
clonejail open my-project --browser none
```

| `--browser` | Opens the editor in a private window of |
| --- | --- |
| `chrome` | Google Chrome |
| `chrome-beta` | Google Chrome Beta |
| `firefox` | Firefox |
| `firefox-dev` | Firefox Developer Edition |
| `none` | No browser. Open the printed link yourself in a private window |

Without `--browser` the editor opens in the default browser of macOS. If this is not one of the four, for example Safari,
clonejail prints a message and uses Google Chrome. To use another browser only for clonejail, set a variable in the configuration of your shell:

```sh
export CLONEJAIL_BROWSER=firefox
```

It accepts the names from the table, and `--browser` has priority over it. `clonejail doctor` shows which browser is used.

The choice of `--browser` is valid for one run and is not saved in the session. `--browser` and `--port` can be before or after
the URL or the name, `--no-install` only before or after a URL.
If the browser is not installed, clonejail prints a warning and the session continues. Use the printed link then.
Safari itself is not supported, because it has no documented option for a private window.

## Sessions

| Command | Effect |
| --- | --- |
| `clonejail <url> [--port N] [--browser NAME] [--no-install]` | Download a repository or a GitHub pull request into a new session, for example `hello-world-k3fq` or `hello-world-pr-42-k3fq` |
| `clonejail open <name> [--port N] [--browser NAME]` | Open the saved code in a new VM. `reopen` is the same command |
| `clonejail list` | Show the name, state, port and URL of all sessions. `ls` is the same command |
| `clonejail clean` | Show leftovers, ask once and remove them. Saved code is kept |
| `clonejail purge <name>` | Delete a session that is not in use, with its code, after a question |
| `clonejail purge --all` | Show all sessions, ask once and delete them with their code. Sessions in use or in an unknown state are skipped |
| `clonejail update` | Build the image again without a cache. Saved sessions use it from the next `open` |
| `clonejail doctor` | Check the setup and the sessions. It changes nothing |

Keep clonejail in its own terminal tab, not in the background. The process forwards the ports and asks about the code.

The editor starts in English, with a dark theme, the settings of `image/settings.json` and the shortcuts of
`image/keybindings.json`. The files are copies, so a change of the settings on the Mac has no effect.
Copilot is turned off, because you should not sign in to the editor. The settings and shortcuts are the personal choice of the author.
A `.vscode/settings.json` of a repository can override these settings. A link that you open yourself, also with `--browser none`, uses
the language of the browser. Changes that you make in the editor exist only in the browser window. The browser and macOS can take
a shortcut before the editor gets it.

The start of a name is enough when only one session matches. Without `--port`, `open` uses the port of the first run.

A saved session contains everything in `/work`: the code, your changes and `node_modules`. Processes, user settings
and extensions of the editor and the history of the terminal are not saved. `open` downloads nothing, gives the saved
volume only to a VM without a network and repeats the isolation check.

Enter, a second Ctrl+C, a closed window, SIGTERM and input without a terminal keep the code. A failed clone, a pull request
that cannot be fetched, an interrupted download and one that takes longer than 20 minutes are deleted without a question.
If the removal of the VM cannot be confirmed, there is no question and the code stays.

| State | Meaning | `open` | `clean` | `purge` |
| --- | --- | --- | --- | --- |
| `active` | Another clonejail uses it | refuses | skips it | refuses |
| `saved` | Code without a VM | opens it | skips it | deletes it |
| `interrupted` | Saved code, a VM is left | removes the VM and opens it | removes the VM, keeps the code | deletes it |
| `incomplete` | The download or the deletion did not finish | refuses | removes everything that is left | removes everything that is left |
| `unknown` | The state file or the labels cannot be trusted | refuses | skips it | refuses |

After SIGKILL or a crash the VM may still run, but the two ports are closed. Run `clonejail list` and `clonejail clean`.
For an `unknown` session, `clonejail doctor` prints the reason and the commands for a manual removal.
Check the names and the labels `clonejail.owner` and `clonejail.role` before you use them:

```sh
container list --all --format json
container volume list --format json
```

The state files are in `~/.local/state/clonejail/sessions`. Do not edit or delete them, because a session without
its file is `unknown`.

Lines of the VM start with `vm │` in the terminal. Text without this prefix comes from clonejail or from Apple container.
Very long lines are cut. `NO_COLOR` turns the colours off. Output of programs that you start in the editor stays in the editor.

## Security model

Report a vulnerability as described in [SECURITY.md](SECURITY.md).

Treat the repository, its dependencies and configuration as hostile. Trust the Mac, Apple container,
the local image, the tools in it and other processes of your account.

- The download VM uses nftables to block private network ranges and the ranges for documentation.
  It allows DNS to its configured resolver and public IPv4 traffic. It drops privileges before Git and the package manager run.
  Installation scripts, pnpm hooks and the Bun scanner configured by the repository are disabled.
- The second VM runs as `node` with `--network none` and `--cap-drop ALL`. Only the session volume is mounted.
  No Mac directory, SSH agent or host credentials are passed into the VM.
- A probe inside the VM runs once before the local ports open. A failed, missing or inconclusive result stops
  startup. The editor must reject a request without the token and accept one with it.
- Two TCP listeners on `127.0.0.1` forward traffic to Unix sockets of the VM. A temporary third listener redirects
  the browser once, so the editor token stays out of the browser arguments. With `--browser none` it does not exist.
- The code of a saved session is hostile too. It is never mounted into a VM with a network again.
- Output of a VM is filtered for control characters and gets a prefix. The editor token is replaced where it appears complete
  in a line. This prevents an accident, not an intention: code in the editor VM can read the token and print it in parts.
- Cleanup checks ownership and confirms removal with a new list before deleting the volume.
  [Tests and limits](docs/guarantees.md) describe what has been verified.

## Known limits

- A vulnerability in the hypervisor, VM kernel, container runtime, image or browser can break isolation.
  The program makes no guarantee about seccomp or no-new-privileges in the editor VM.
- Git, npm, pnpm and Bun parse hostile files with public network access. The firewall does not block public services.
  With `--no-install` only Git does.
- The startup probe cannot detect later changes. There is no independent comparison of the full VM configuration.
- The browser runs on the Mac and has network access. Pages can send data out or try to reach local services.
  Private windows of one browser can share cookies, including cookies for different ports on 127.0.0.1.
  Close other private windows before use. Avoid concurrent sessions and close all private windows afterwards.
- clonejail asks the browser for a private window but cannot check the result. If a policy on the Mac turns off incognito mode,
  Chrome opens a normal window. Firefox shows an error page instead of the editor in this case.
- The application port has no authentication of its own. Local processes can reach it.
  Do not sign in to the editor or paste credentials into it. Treat copied files as untrusted.
- There is no automatic cleanup after SIGKILL. If it happens while a VM starts, Apple container can finish the start
  after `clonejail clean`. A saved session is `interrupted` again, so repeat `clonejail clean`. After an unfinished download
  the state file is already deleted. The late VM is `unknown`, `clean` skips it and it has network access. `clonejail doctor`
  prints the command that deletes it.
- Only `/work` has a size limit of 20 GB. The root disk of a VM can grow up to about 500 GB in Apple container 1.8.0, so
  hostile code can fill the disk of the Mac. Ctrl+C deletes the VM together with this disk.
- The firewall of the download VM cannot detect a redirect to the Mac from a public address. Do not create one with
  `container system dns create --localhost`.
- After SIGKILL an idle process `container logs --follow` can stay. It holds neither the VM nor the session.
  Find it with `pgrep -fl 'container logs --follow clonejail-'` and stop it with `kill`.
- Unsaved changes in the browser are lost at Ctrl+C. Save the files first.
- An `unknown` session keeps its code, but `open` refuses it. What happens with it is your decision.
- Avoid concurrent image builds because they share the Apple builder. clonejail never deletes an old image. After
  a change of the image files it keeps its old tag, otherwise it stays without a tag. `container image list` shows the images,
  `clonejail doctor` prints the tag in use. Delete an old one with `container image delete clonejail:<tag>`.

## Uninstall

Delete the code of all sessions first. The command asks once and skips sessions in use or in an unknown state,
so check that the list is empty:

```sh
clonejail purge --all
clonejail list
container image list
```

Only when no session is left, delete the image with the tag from the list, then the program, the completions and the state files:

```sh
container image delete clonejail:TAG
rm -f ~/.local/bin/clonejail
rm -f ~/.local/share/zsh/site-functions/_clonejail ~/.local/share/fish/vendor_completions.d/clonejail.fish
rm -rf ~/.local/state/clonejail
```

## Tests

`mise run check` builds the CLI and runs static checks and tests with fake commands.
`mise run isolation` uses real Apple VMs and requires the current local image, a running service,
the default Apple bridge at `192.168.64.1`, Python 3, GitHub and the npm registry.
It does not build the image or open a browser.

## License

[MIT](LICENSE). The license covers only clonejail. The image contains software with licenses of its own.
clonejail is not affiliated with Microsoft or Apple.
