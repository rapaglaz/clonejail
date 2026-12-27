# Usage

The [README](../README.md) describes the installation, the first run and the commands.

## Pull requests

```sh
clonejail https://github.com/owner/project/pull/42
```

The session has the code of the pull request on the branch `pr-42`, and the dependencies are installed from its lockfile. The link
of the tabs `files`, `changes`, `commits` and `checks` works too, but a link to one commit or to a comment is refused. The code is the state at the
time of the download. In the terminal of the editor, show the changes of a pull request to the default branch with:

```sh
git diff origin/HEAD...
```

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
it can replace the flat `node_modules` and then fail, because the cache of Bun stayed in the deleted download VM.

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
`node_modules` still belongs to the revision that was downloaded.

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

Closing the browser does not end the session. To return, press Enter in the terminal of the session. clonejail shows the links again
and opens a new private window in the same browser. With `--browser none` it only shows the links.
Enter does nothing in the first two seconds after the editor opens or after the last line typed in the terminal,
so a key that is held down opens one window.
Changes that were not saved before the browser was closed can be lost.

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

Enter, a second Ctrl+C, a closed window, SIGTERM and input without a terminal keep the code. A failed clone, a pull request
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

## Output in the terminal

Lines of the VM start with `vm │` in the terminal. Text without this prefix comes from clonejail or from Apple container.
Very long lines are cut. A line of the VM is red when it mentions an error, and yellow when it mentions a warning or dependencies
that were not installed. Red has priority when both fit, for example when the installation of the dependencies failed.
clonejail highlights its links, questions and results. `NO_COLOR` turns the colours off.
Output of programs that you start in the editor stays in the editor.

## Shell completions

`mise run install` installs the completions for zsh and fish into `~/.local/share`. They work in a new terminal.
For zsh, `~/.local/share/zsh/site-functions` must be in `fpath` before `compinit`. The completions offer the names of the sessions.
They do not start the service of Apple container, so there are no names while it is stopped. `clonejail list` in a terminal starts it.
