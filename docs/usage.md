# Usage

The [README](../README.md) describes the installation, the first run and the commands.

## Pull requests

```sh
clonejail https://github.com/owner/project/pull/42
clonejail https://gitlab.com/owner/project/-/merge_requests/42
clonejail https://codeberg.org/owner/project/pulls/42
```

The form of the link decides, so other public servers with GitLab, Forgejo or Gitea work too. For Forgejo and Gitea the owner must
directly follow the name of the server. Links to a pull request of Bitbucket are refused, because Git finds no ref for it there.

On your own GitLab server, a repository in a group `pulls` whose name is only a number looks like a pull request of Forgejo.
Add `.git` to its link, for example `https://git.example.com/group/team/pulls/2048.git`. The same applies to a repository in a
group below it, for example `https://git.example.com/group/team/pulls/2048/tool.git`. For gitlab.com and for sessions that
are saved already this is not needed. In a group `merge_requests` such a repository needs `.git` on every GitLab server, also on
gitlab.com, because its link looks like an old link to a merge request.

The session has the code of the pull request on the branch `pr-42`, for GitLab `mr-42`, and the dependencies are installed from its lockfile. The link
of a tab, for example `files`, `commits` or `diffs`, works too, but a link to one commit or to a comment is refused. The code is the state at the
time of the download. In the terminal of the editor, show the changes of a pull request to the default branch with:

```sh
git diff origin/HEAD...
```

GitLab deletes the ref of a merge request [14 days after it was closed or merged](https://docs.gitlab.com/user/project/merge_requests/merge_request_troubleshooting/).
The download then ends with `couldn't find remote ref`. Use the link of the repository instead.

## Dependencies

The download VM clones the repository and installs dependencies with pnpm, npm or Bun.
It checks for `pnpm-lock.yaml` first, then `package-lock.json` or `npm-shrinkwrap.json`, then `bun.lock` or `bun.lockb`.
With only `yarn.lock` it skips installation. Without a lockfile, a `packageManager` value starting with `bun@`
in `package.json` selects Bun. The version comes from the image.
If the installation fails, for example because of a private package, the code is kept and a line with `CLONEJAIL_SKIPPED`
is printed. `open` does not repeat the installation. Download the repository again when the cause is gone.

### Bun

During the download Bun ignores the project's `bunfig.toml` and `.env` files, so a private registry or `minimumReleaseAge` there
has no effect. It always creates a flat `node_modules`, also if the project uses the isolated linker.
In the offline editor you can use `bun run` and `bun test` with the project's configuration. Do not run `bun install` there:
it can replace the flat `node_modules` and then fail, because the cache of Bun is deleted after the download.

### Native modules

Installation scripts did not run, so native modules are not compiled. Compile one in the editor, also in a Bun project, with
`npm rebuild <package> --ignore-scripts=false`. It fails for a package that does not support the Node.js or Python of the image.
Add `--force` if `devEngines` in `package.json` requires Bun.

### Without dependencies

To read the code without its dependencies, skip the installation. Then only Git reads the hostile files while the VM has a network,
and a big project is ready sooner:

```sh
clonejail https://github.com/owner/project --no-install
```

The dependencies cannot be added to this session later, because the editor VM has no network. Download the repository again without the option.

## Branches and tags

The clone contains all branches and tags, so `git switch develop` or `git switch --detach v2.4.0` works in the offline editor.
`node_modules` still belongs to the revision that was downloaded. Use the link of the repository, because a link to a branch, like
`https://github.com/owner/project/tree/develop`, is refused.

## Submodules

Submodules are not downloaded, and a message says so. Their directories are empty. The editor VM has no network, so
`git submodule update` does not work there either. Open the repository of a submodule in a session of its own.

## Port of the application

```sh
clonejail https://github.com/owner/project --port 3000
```

The port defaults to 4200, the port of `ng serve`, and accepts values from 1024 to 65535.
Start your application on that port in the terminal of the web editor. If a program on the Mac already uses the port,
clonejail takes another free port on the Mac, and the application keeps its port in the VM. Open the printed application link
in the same private window. The editor uses a separate local port. Its printed link contains a token, so keep it private.

## Browser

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

## Editor

The editor starts in English, with a dark theme, the settings of `image/settings.json` and the shortcuts of
`image/keybindings.json`. The files are copies, so a change of the settings on the Mac has no effect.
Copilot is turned off, because you should not sign in to the editor. The settings and shortcuts are the personal choice of the author.
A `.vscode/settings.json` of a repository can override these settings. A link that you open yourself, also with `--browser none`, uses
the language of the browser. Changes that you make in the editor exist only in the browser window. The browser and macOS can take
a shortcut before the editor gets it.

## Saved sessions

The start of a name is enough when only one session matches. Without `--port`, `open` uses the port of the first run.

A saved session contains everything in `/work`: the code, your changes and `node_modules`. Processes, user settings
and extensions of the editor and the history of the terminal are not saved. `open` downloads nothing, gives the saved
volume only to a VM without a network and repeats the isolation check.

When `/work/repo` was renamed or deleted in the terminal of the editor, `open` shows `/work` instead.

Enter, a second Ctrl+C, Ctrl+\, a closed window, SIGTERM and input without a terminal keep the code. A failed clone, a pull request
that cannot be fetched, an interrupted download and one that takes longer than 20 minutes are deleted without a question.
If the removal of the VM cannot be confirmed, there is no question and the code stays.

### States

| State | Meaning | `open` | `clean` | `purge` |
| --- | --- | --- | --- | --- |
| `active` | Another clonejail uses it | refuses | skips it | refuses |
| `saved` | Code without a VM | opens it | skips it | deletes it |
| `interrupted` | Saved code, a VM is left | removes the VM and opens it | removes the VM, keeps the code | deletes it |
| `incomplete` | The download or the deletion did not finish | refuses | removes everything that is left | removes everything that is left |
| `unknown` | The state file or the labels cannot be trusted | refuses | skips it | refuses |

### After a crash

After SIGKILL or a crash the VM may still run, but the two ports are closed. Run `clonejail list` and `clonejail clean`.
For an `unknown` session, `clonejail doctor` prints the reason and the commands for a manual removal.
Check the names and the labels `clonejail.owner` and `clonejail.role` before you use them:

```sh
container list --all --format json
container volume list --format json
```

The state files are in `~/.local/state/clonejail/sessions`. Do not edit or delete them, because a session without
its file is `unknown`.

### Old images

A new version of clonejail can need a new image. `clonejail clean` shows the old ones together with the other leftovers and deletes them after
the same question. An image is old when it was built before the image of the clonejail that you run, and no container uses it. So these images stay:

- the current image, because a new build needs your consent to the license again
- an image that was built later, for example by a version in another directory
- an image with a second tag, or with a tag that clonejail did not create

The list shows when each old image was built. `clonejail update` builds the current image again, so after it the image of another version is
old too, even if that version is newer. Look at the dates before you answer `y`. Without its image, the other version needs a new build and
your consent to the license again.

The size in the list is the one of the packed layers. Apple container also keeps an unpacked copy of an image, so an image needs more space on the disk,
about 2.4 GB instead of 0.7 GB. The line below the list shows the real space of all images, also those of other programs, because Apple container
does not tell it for a single image. `clonejail doctor` shows the same space and the number of old images.

`clonejail images` shows all images of clonejail without a question and removes nothing. The column `NOTE` compares each one with the current image.
It does not check whether a container uses the image, so `clean` can keep one with the note `built earlier`.

After `clonejail update` the replaced image has no tag, so `clean` does not show it. Apple container frees its space with the next deletion of an image.
Without the current image nothing is old. Build it first with `clonejail update`.
When there are old images and an active session has no VM, `clean` deletes no image and says so. The session starts, or it waits for an answer
to the question about the code. `clean` also deletes no image when a list of Apple container fails, or when Apple container uses
another default registry than `docker.io`. An image of clonejail that cannot be read stops it too, until you delete that image with
`container image delete clonejail:<tag>`.
The image of a VM that `clean` has just removed is deleted by the next `clean`.

`clonejail clean --all` removes the other images of clonejail too: the current one, those that were built later and those without a date.
It lists them separately in yellow with the reason why `clean` keeps them, and asks the same question. It also works without the current image.
Afterwards `open` asks for `clonejail update` first, and a new session builds the image. Both need your consent to the license again.
Saved code stays. An image that a container uses or that has a second tag stays too, and the line `Kept` says why.
The current image also stays while a session is active, even if its VM uses another image. Close the session and repeat the command.

An older version that is still installed needs its image again. Its saved sessions stay, but `open` asks for `clonejail update` first.

## Download without a connection

A VPN on the Mac can turn off the forwarding of IPv4. Then the download VM cannot reach servers like github.com, and the download
ends after about two minutes with `Could not connect to server`. `clonejail doctor` shows a warning in the line `Network`.
Disconnect the VPN and turn the forwarding on again:

```sh
sudo sysctl -w net.inet.ip.forwarding=1
```

A restart of the Mac resets it too, because the service of Apple container turns it on when it starts.

## Output in the terminal

Lines of the VM start with `vm │` in the terminal. Text without this prefix comes from clonejail or from Apple container.
Very long lines are cut. A line of the VM is red when it mentions an error, and yellow when it mentions a warning, dependencies
that were not installed or submodules that were not downloaded. Red has priority when both fit, for example when the installation
of the dependencies failed.
clonejail highlights its links, questions and results. `NO_COLOR` turns the colours off.
Output of programs that you start in the editor stays in the editor.

## Shell completions

`clonejail completion` with `bash`, `zsh` or `fish` shows the line below for this shell and changes nothing. In a pipe or a file it prints the
completion itself. Add the line of your shell to its configuration, after the lines that put `clonejail` into `PATH`, for
example `mise activate`. It works in a new terminal:

```sh
# fish: ~/.config/fish/config.fish
clonejail completion fish | source

# zsh: ~/.zshrc, after compinit. Oh My Zsh and similar frameworks run it, otherwise add the first line too
autoload -Uz compinit && compinit
eval "$(clonejail completion zsh)"

# bash: ~/.bashrc
eval "$(clonejail completion bash)"
```

After an update of clonejail, a new terminal uses the completion of the new version. The bash of macOS reads `~/.bash_profile`
instead of `~/.bashrc` in a new terminal, so add the line to that file if it does not load `~/.bashrc`.

A file is the alternative, for example `clonejail completion fish > ~/.config/fish/completions/clonejail.fish`. The shell then does not
run clonejail at the start, but you have to write the file again after each update.

`mise run install` writes such files for the three shells into `~/.local/share`, so its users need none of the lines above:

- fish loads its file without further setup.
- zsh needs `~/.local/share/zsh/site-functions` in `fpath` before `compinit`.
- bash needs the package bash-completion 2, which does not support the bash 3.2 of macOS.

Delete old files when you change to the lines above. The shell can load them too, and then offers what an old version supported:

```sh
rm -f ~/.config/fish/completions/clonejail.fish ~/.local/share/fish/vendor_completions.d/clonejail.fish
rm -f ~/.local/share/zsh/site-functions/_clonejail ~/.local/share/bash-completion/completions/clonejail
```

The completions offer the names of the sessions. They do not start the service of Apple container, so there are no names while
it is stopped. `clonejail list` in a terminal starts it.
