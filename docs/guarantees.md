# Guarantees of a session

The tests cover the cases below. A fake command tests decisions of the CLI. A real VM tests the behaviour
of the installed Apple container and the local image. CI runs only the first group.

## CLI and fake commands

| Failure or risk | Expected result | Test |
| --- | --- | --- |
| Unsupported option, engine, URL with credentials, invalid port or browser, an option without a value or given twice | Refuse before calling the engine | `TestWrongArguments`, `TestArguments` |
| A link to one commit, a range or a comment of a pull or merge request, or with a query | Refuse before calling the engine and name the supported link. The session could show another revision | `TestPullRequest`, `TestMergeRequest` |
| A link to a pull request of Bitbucket, or to a merge request of GitLab in the old form without `/-/` | Refuse before calling the engine and name the supported link | `TestMergeRequest` |
| A repository on gitlab.com in a group `pulls` whose name is only a number | It is no pull request. A session that an earlier version saved keeps its name | `TestMergeRequest`, `TestTitle` |
| A link to another page of GitHub, for example a branch, a file or an issue | Refuse before calling the engine and name the supported link | `TestGitHubPage` |
| `--no-install` with a command that downloads nothing, for example `open` | Refuse before calling the engine | `TestWrongArguments` |
| `--no-install` with a URL | The download gets the option | `TestNoInstall` |
| The download takes too long | Delete it. The message names `--no-install`, unless it was used | `TestDownloadTimeout` |
| A session of a pull or merge request of GitHub, GitLab or Forgejo | The label keeps the link without the tab. The download gets the repository, the ref and the name of the branch | `TestPullRequest`, `TestMergeRequest`, `TestTitle` |
| The service is stopped | Start it once, check it again and continue. A running service is not started again | `TestServiceStart` |
| The service is stopped, and `doctor`, or `list` or `images` without a terminal is used, for example by the completions | Give the start command and leave the service alone | `TestServiceNotStarted` |
| The service does not answer, or its state is not clear | An error with the start command, no start. `doctor` says that the state is unknown, and not that the service is stopped | `TestServiceNotStarted`, `TestArguments`, `TestDoctorUnclearService` |
| Apple container is not installed | An error with the address of the project, and no advice to start the service | `TestNotInstalled`, `TestDoctor` |
| Apple container prints a warning | It goes to stderr, so stdout of `list` has only the table. A closed stderr does not stop the command | `TestListWarning`, `TestListWarningUnread` |
| The start of the service fails, is interrupted or has no effect | An error with the start command. No volume and no download | `TestServiceStartFails` |
| License refused, Ctrl+C, end of input or no terminal | No image build, volume creation or download | `TestLicenseRefused`, `TestUpdate` |
| A question that is not visible, because the output goes to a file, to `/dev/null` or fails | No answer counts, nothing is deleted or built | `TestInvisibleQuestion`, `TestAnswer`, `TestLicenseNotShown` |
| `--help` or `-h` together with a command and any other words, for example `purge <name> --help` | Only the help of this command, status 0. Nothing is started, changed or deleted | `TestCommandHelp` |
| Ctrl+C at the question of `clean` or `purge` | Nothing is removed. An error names the signal, with status 1. The answer no has status 0 | `TestInterruptedQuestion` |
| Ctrl+C during the build of the image | The error names the signal | `TestInterruptedUpdate` |
| An answer without the end of the line or with more than 100 characters | It does not count, also when it starts with `y` | `TestAnswer` |
| Messages cannot be shown during cleanup, for example after the window is closed | The VM is removed anyway | `TestCleanupWithoutScreen` |
| The check of the image fails or is interrupted | An error, never "missing". No license question and no build | `TestImageUnknown` |
| The check of the service is interrupted | `doctor` says that its check is not complete, the other commands name the signal. No advice to start the service | `TestServiceUnknown` |
| The port is in use on the Mac, also on all addresses or only on IPv6 | Take another port. The other program keeps its address | `TestBusyPort` |
| Completion offers a session in use or in an unknown state, an option that the command refuses, or not all browsers | Offer only names and options that the command accepts, and each browser | `TestBashCompletion`, `TestZshCompletion`, `TestFishCompletion`, `TestListColumns` |
| `completion` with an unknown shell, an option or a surplus word, or a script that differs from the file of this version | Refuse it, or print the exact file. Only in a terminal it prints the instructions for the shell instead. It needs no Apple container, home directory or terminal, because each new terminal can run it | `TestWrongArguments`, `TestCompletion`, `TestCompletionInTerminal` |
| Builder already running or stopped | Leave a running one alone. Stop one that was stopped before, but do not delete it, unless the build is interrupted before the builder runs. Then a message names the lost cache. If the build fails on its own and the builder does not run, keep it and name the command that removes it, because its VM may still run. Remove a new builder, also after a build failure. A failed cleanup is a warning and does not change the result of the build | `TestBuilder`, `TestFailedBuild`, `TestInterruptedBuild`, `TestUpdate` |
| Terminal control characters from the VM | Remove control characters except tabs and newlines | `TestTerminal`, `TestFailures` |
| Missing ownership, a different role or a foreign resource | Refuse use or removal | `TestFailures` |
| Failed download or remaining download VM | Do not start the editor VM. Delete an unfinished download without a question | `TestFailures`, `TestInterrupt` |
| Probe exits with 1 or 2, returns no output or hangs | No editor link. Remove the VM and keep the code | `TestFailures`, `TestProbeTimeout`, `TestOpenFailures` |
| Ctrl+C during download, startup or probe, or Ctrl+\ during download, followed by the same key again | Continue cleanup independently of the interrupted command | `TestInterrupt` |
| A failed, incomplete or duplicate list, or a successful deletion with a remaining VM | Warn that the VM may still run and keep the volume | `TestFailures` |
| A remaining volume | Report the manual removal command and keep the state file | `TestClean` |
| The language of the browser is not English | The redirect sets a cookie, so the editor is in English | `TestSession` |
| Editor accepts anonymous access or rejects the token | Refuse the session. Require 403 without the token and 200 or 302 with it | `TestEditor` |
| A token in process arguments or a reusable redirect | Pass the token by environment only to the editor, not to the whole VM, and redirect the browser once | `TestSession`, `TestBrowser` |
| The browser never asks for the redirect | Its port closes after 30 seconds, the session continues | `TestRedirectLimit` |
| The editor opens in a normal window | Pass the option for a private window to each browser | `TestBrowser` |
| `--browser none` | Only the printed link. No browser starts | `TestBrowser` |
| The browser is not installed | A warning with its name. No other browser starts and the session continues | `TestBrowser` |
| The command `open` does not return | Stop it after 30 seconds with the same warning, the session continues | `TestBrowser` |
| Ctrl+C while the browser starts | The session ends without a warning about the browser | `TestBrowser` |
| No `--browser` | `CLONEJAIL_BROWSER`, then the default browser of macOS. An unsupported or unknown one is replaced by Chrome with a message, never opened without the option for a private window | `TestDefaultBrowser`, `TestDoctorBrowser` |
| macOS does not answer the question about the default browser | Chrome with a message after 3 seconds. Ctrl+C ends the session at once and opens no browser | `TestSystemBrowserLimit`, `TestDefaultBrowser` |
| A wrong name in `CLONEJAIL_BROWSER` | Refuse a session before calling the engine, unless `--browser` is used. The other commands work | `TestDefaultBrowser` |
| `open` after a run with another browser | The default browser again, the choice is not saved | `TestOpen`, `TestBrowser` |
| SIGINT, SIGTERM, SIGHUP or SIGQUIT (Ctrl+\) during use | Delete the containers and the socket directory, keep the code | `TestSession`, `TestCtrlC` |
| Ctrl+C in a terminal | Ask only after the removal of the VM is confirmed. Only `y` deletes the code | `TestCtrlC`, `TestNoQuestionWithoutProof` |
| Keys pressed before the question | They are not an answer | `TestEarlyAnswer` |
| SIGKILL during download or use | `incomplete` or `interrupted`. `clean` deletes the code only in the first case | `TestKilled` |
| A VM of a saved session that starts after `clean` | `interrupted` again, a second `clean` removes it, the code stays | `TestKilled` |
| A VM of an unfinished download that starts after `clean` | `unknown`. `clean` skips it, `doctor` prints the command that deletes it | `TestKilled` |
| Empty, damaged, unreadable or missing state file | `unknown`. No command changes the session or creates the file | `TestUnknownState` |
| A repository saved by 0.5 whose URL now looks like a pull request, for example `https://git.example.com/a/b/pulls/2048` | It stays a repository and keeps its name, so `open` and `purge` still work | `TestOpenOldName` |
| Name, URL, port, owner or role in the labels do not fit | `unknown`, nothing removed | `TestUnknownLabels` |
| State cannot be saved before the download | No volume | `TestSyncFailure` |
| State cannot be saved after the download or at `open` | No editor VM, the code is kept. When the file still contains `C`, the message names `clean` and not `open` | `TestSyncFailure` |
| State file deleted or replaced while waiting for the lock | Refuse | `TestLock` |
| Session starts or changes while `clean` or `purge` asks | Not touched | `TestCleanDecidesAgain` |
| Session is opened and saved again while `purge` asks | Not deleted, although the state is the same as before | `TestPurgeAfterUse`, `TestPurgeAll` |
| `clean` and saved code | Never deleted. `clean <name>` is refused and names `purge` | `TestClean`, `TestWrongArguments` |
| Old images of clonejail fill the disk | `clean` lists them above its question with the local date of their build and their packed size, deletes them only after `y` and prints each removed tag | `TestCleanImages` |
| The size of an image or the space of all images cannot be read | `clean` says so or leaves out the size, and still deletes the old images after `y`. `doctor` shows a warning and keeps its status | `TestCleanImages`, `TestDoctorImages` |
| The current image, one that was built later, one without a date or an image of another program | `clean` without `--all` never deletes it. Without the current image it deletes none | `TestCleanKeepsImages` |
| `images` | Lists all images of clonejail with their relation to the current one. It deletes nothing and says when the current image is missing | `TestImages` |
| `images`, and the list of images fails or is incomplete | An error, never "No images" | `TestImagesUnknown` |
| Ctrl+C while `images` reads the images or their space | An error and no table, so that a script does not continue | `TestImagesInterrupted` |
| `clean --all` | Lists all images of clonejail above its question, those that `clean` keeps with the reason. Deletes them only after `y`, but never saved code or an image of another program | `TestCleanAll`, `TestRemovalList` |
| `clean --all`, and a container uses an image or it has a second tag | The image stays, and a message above the question says why | `TestCleanAll` |
| `clean --all` while a session is active, for example while `open` replaces a VM with an old image that a crash left | The current image stays, and a message says why | `TestCleanAll` |
| `clean --all`, and the images or their use are unknown | It deletes no image and says why. It still removes the leftovers of sessions | `TestCleanAll` |
| `update` builds the current image again, and another version has an image from before | This image is old too, also when that version is newer. `clean` lists it with its date and deletes it only after `y` | `TestCleanKeepsImages`, `TestCleanImages` |
| A container uses an old image, also a stopped container or under another name | The image stays | `TestCleanKeepsImages`, `TestAppleSession` |
| An old image has a second tag | Both stay, because Apple container could delete the wrong one | `TestCleanKeepsImages` |
| The list of images fails, is incomplete or misses an existing image of clonejail, for example one that cannot be read, or the current image has no date | `clean` deletes no image and never says "Nothing to clean". It shows the reason above the question and still removes the leftovers of sessions | `TestCleanImagesUnknown` |
| There are old images, but the list of containers is incomplete, or an active session has no VM, for example at the question about the code | `clean` deletes no image and says why. It still removes the leftovers of sessions | `TestCleanImagesUnknown`, `TestCleanDuringQuestion` |
| There is no old image, and an active session has no VM | "Nothing to clean", status 0 | `TestCleanDuringQuestion` |
| A container or a session starts, or an old image is built again, while `clean` asks | The image stays, and an error names it. A reason that stops all images appears once | `TestCleanImagesAgain`, `TestCleanImagesOneReason` |
| An old image disappears while `clean` runs | No error | `TestCleanImagesAgain` |
| A deleted image is still in the short list, but not in the one with details | An error. It is not reported as removed | `TestCleanImagesAgain` |
| An old image is gone, but its deletion reports an error | A warning that its space may not be free, status 0 | `TestCleanImagesAgain` |
| An old image remains after its deletion, or a new list cannot confirm the deletion | An error, for a remaining image with the command for the removal. It is not reported as removed, and the other images are still deleted | `TestCleanImages`, `TestCleanImagesAgain` |
| The list of sessions or images above the question cannot be shown | Nothing is deleted, also after the answer `y` | `TestListNotShown` |
| `purge --all` with sessions in use or in an unknown state | Skip and name them, delete the others after one question | `TestPurgeAll`, `TestUnknownState` |
| `open` or `purge <name>` of an active session, a name with more than one match | Refuse | `TestOpen`, `TestPick` |
| `open` without the image or the volume | Refuse, download and create nothing | `TestOpenFailures` |
| `clean --all` deletes the image after `open` or a new session started, but before its lock | Refuse, start no VM. `open` changes nothing, a new session leaves nothing behind | `TestImageDeletedBeforeLock` |
| A failed list | An error, never "no sessions" | `TestListError` |
| `update` without consent or with a failed build | The current image stays | `TestUpdate` |
| The service runs, but macOS does not forward IPv4, for example because of a VPN | `doctor` warns and names the command that turns it on, with status 0 | `TestDoctorNetwork` |
| `doctor` without the command, service or image | A hint, status 1 and no command that changes something | `TestDoctor` |
| VM output with control characters, an imitated question, the complete token in a line or an endless line | Filter, prefix, token replaced, limit, no wrapping in the terminal | `TestVMLog`, `TestScreen`, `TestLogOfSession` |
| The terminal is stopped, for example with Ctrl+S | The log waits in a file of the VM, so the editor continues | `TestAppleSession` |
| A command ends successfully while the terminal is stopped, for example the download or the probe | Its result counts, also when the terminal continues after the limit of the command. The output waits and appears completely | `TestEndInStoppedTerminal`, `TestCleanImageMessages` |
| The download fails while the terminal is stopped | The reason appears when the terminal continues, before the result, but not after the limit of the download | `TestFailureInStoppedTerminal` |
| The probe fails while the terminal is stopped | Remove the VM at the latest at the limit of the probe, one minute, also when the terminal does not continue | `TestFailedProbeInStoppedTerminal` |
| A process that a command leaves in the background keeps its output open or writes to it | The result counts after at most one second of waiting, with the whole output of the command | `TestHelperProcess` |
| The session ends while the terminal is stopped and the log of the VM waits for it | Remove the VM, and an unfinished download, without waiting for the terminal. The messages and the question appear when it continues, without more lines of the log. The rest of the log can be lost | `TestStoppedTerminal`, `TestSilentLog`, `TestAppleSession` |
| Code in the editor VM closes `/work` or `/work/repo`, also for itself | `open` works again, because the main process does not start in `/work` and the start of the editor opens both | `TestSession`, `TestAppleSession` |
| Code in the editor VM renames or deletes `/work/repo`, or replaces it with something that cannot be opened | `open` works again. The editor shows `/work` with the rest of the code, and a warning is in its log | `TestAppleDownloadEnd` |
| The editor ends on its own | The VM ends with it, and so does the session, unless code in the VM deleted the socket of the editor. The code is kept | `TestAppleSession` |
| A command in the VM deletes everything in `/tmp` | The editor still accepts new connections | `TestAppleSession` |
| The editor cannot start, for example because its files cannot be copied | The reason is in the log of the editor | `TestAppleSession` |
| The editor does not answer within a minute | An error that names the editor and its log. Remove the VM and keep the code | `TestSilentEditor` |
| Accepting a connection on one of the two ports fails for a moment | The port works again | `TestForwardAfterError` |
| The command that shows the log of the editor fails | A warning, the session continues | `TestLogOfSession`, `TestAppleSession` |
| Code in the editor VM runs a program that gives it more privileges, for example a setuid program | The editor and the command that shows its log start with `no_new_privs`, and all their programs inherit it. So no process of `node` is left that code could use to avoid it | `TestSession`, `TestAppleSession` |
| The probe has not passed | The editor server does not start | `TestSession`, `TestFailures` |
| Code in a VM creates a user namespace to become root in it and to reach more code of the VM kernel | The kernel of both VMs refuses it, the limit of user namespaces is 0. The editor does not start when the probe finds another limit | `TestSession`, `TestAppleDownload`, `TestAppleSession` |
| Hostile code fills the disk of the Mac from the editor VM | The main process has its own user, `/tmp` and the home directory have a size limit, and the kernel is silent | `TestSession`, `TestAppleSession` |
| Hostile code fills the disk of the Mac from the download VM | The root disk is read-only, `/work`, `/tmp` and the home directory have a size limit, only the first 10 MB and the last 4 KB of the output reach the Mac, and the kernel is silent. The download continues after the limit of the output, and its status counts | `TestSession`, `TestAppleDownload`, `TestAppleDownloadEnd` |
| A setuid program or a device file in `/work`, `/tmp` or the home directory, also from an earlier VM of a saved session | Both VMs mount these places with `nosuid` and `nodev`, so a setuid program does not change the user. The editor does not start when the probe misses one of the options, also for `/dev/shm` | `TestSession`, `TestAppleSession`, `TestAppleDownloadEnd` |
| The cache of a package manager cannot be deleted | A warning, the code is kept | `TestAppleDownloadEnd` |
| The repository has submodules | A warning that they are not downloaded, also without `.gitmodules`. A `.gitmodules` that is left over gives no warning | `TestAppleDownloadEnd` |
| The default branch has the name of the branch for the request, for example `pr-42` | The branch gets the code of the request. The default branch is still there as `origin/HEAD` | `TestAppleDownloadEnd` |
| The download leaves a process in the background | Stop it, the download ends at once | `TestAppleDownloadEnd` |
| The VM ends on its own, also before the editor answers | Close the ports, keep the code. Say that the editor ended, or show the last output of the main process. If `open` hangs, this can take about 30 seconds longer | `TestVMStops` |

## Real Apple VMs

`TestAppleDownload` checks the same test server on the Mac before and after the firewall rules.
The registry must remain reachable and the ranges for documentation must be refused. The probe must detect an internet route in this VM,
but no writable root disk and no access to the log on the Mac. The caches of the package managers must be deleted, and none may be in the home directory.
The test substitutes a local fixture for Git and runs the image's fetch script with npm, pnpm and Bun.
Each manager must create its lockfile without creating the postinstall marker. pnpm must not run `.pnpmfile.mjs`.
Bun must install a local dependency with only one of `packageManager`, `bun.lock` or `bun.lockb`. It must leave the
existing lockfile unchanged, ignore the setting in `.env` that skips installation and never run the scanner from `bunfig.toml`.
It must create a flat `node_modules` in a workspace whose `bunfig.toml` asks for the isolated linker.
With `--no-install` the project that got a lockfile from npm before must stay without one.
A damaged lockfile, including `bun.lockb`, must keep the code. A failed clone must be an error, and so must a pull request that cannot be fetched or checked out after the clone, also with `--no-install`.

In a separate offline VM without these protections, the probe must detect a writable root disk, access to the log on the Mac,
the token of the editor in the environment, the missing limit of user namespaces and the missing mount options. There, running each postinstall script explicitly must create its marker. Without the protection,
pnpm must run its hook and Bun must run the scanner even with `--ignore-scripts`. A test with `bun test` must read
the dependency from the flat `node_modules` of the download VM. `bun pm trust` must compile a native module without a network,
and so must `npm rebuild` if the package is already trusted and the project turns off its scripts.

`TestAppleDownloadEnd` runs commands in the download VM. One that writes 30 MB must finish, leave about 10 MB and its last message on the Mac
and keep its status. One that leaves a process in the background must end at once. With fakes for Git, npm and `rm`, the fetch script must
delete a cache that contains a closed directory, and it must keep the code when the cache cannot be deleted.
With the real Git and a local repository, it must recognise submodules and check out a request whose branch has the name of the
default branch. The start script runs with a fake server and must open `/work` when `/work/repo` is missing, a file or a broken link.

`TestApplePullRequest` downloads a pull or merge request from GitHub, GitLab and code.forgejo.org. Each comes from a fork.
In a VM without a network, the branch must be at the known commit and must differ from the default branch. The one of GitLab
is open, and the test asks the server for its commit, because its author can still push. If it is closed, the test needs
another one, because GitLab deletes the ref after 14 days.

`TestAppleImage` reads the real list of images, which must have the date of the build, and gives the current image a second tag. This tag must not be old. Its deletion must leave
the current image, and a second deletion must be no error. The test never runs `clean`, because that would delete the old images of the owner.

`TestAppleDefaultBrowser` asks the real macOS for the default browser and expects the name of an application. It starts no VM.

`TestAppleSession` clones `octocat/Hello-World` over HTTPS. Only the browser launcher and the list of images for `clean` are replaced. Each step is a separate
process in a terminal. The test checks the probe, the editor response, the application port and a connection attempt
from the VM. It writes one file to `/work` and one to the home directory, then answers the question after Ctrl+C with Enter.
Before that it closes `/work` and `/work/repo` for everybody, and `open` must still work.
While the VM runs, the list of containers must name its image like the list of images does. The step `clean` sees only the current image, so that
the old ones of the owner stay. After everything in `/tmp` was deleted, the
editor must accept new connections. A second start of the editor whose files cannot be copied must leave the reason in its log.
As `node`, it looks for writable files and directories: only `/work`, `/tmp`, the home directory, `/dev/shm` and `/dev/mqueue`
are allowed, and the first four must have their own size limit. Small writes to other places of the root disk must fail, and so must
mounting it again. A text that is written to all open outputs in the VM must reach the terminal, but not the log that
Apple container saves on the Mac.
While the terminal is stopped, the editor must answer, and the last line of the log must appear afterwards.
When only the command that shows the log is killed, the session must continue and the editor must answer. When the editor ends,
the VM and the session must end, and the message must name the editor. SIGTERM must remove the VM while the terminal is stopped. After SIGKILL and `clean`, no command that shows the log may be left.
An access error during the check of a path must give an inconclusive result of the probe. Without `nosuid` or `nodev` for only one of
`/work`, `/tmp`, the home directory and `/dev/shm`, the probe must fail. For this the test changes the list of mounts that the probe reads.
The server must read `image/settings.json`, know its theme and the extension with the shortcuts, and answer a German
browser in English when the cookie is set.
After `open` the first file is there, the second one is not, and the VM is still offline.
Then the process gets SIGKILL, `clean` removes the VM and `open` still finds the file. A VM of the same session that the test
starts after `clean` stands for a late start: a second `clean` removes it. At the end, the answer `y` must leave
no container, volume or state file.

## Scope

A crash of the Mac is not tested. SIGKILL, a left VM and a simulated failure of `Sync` stand for it.
`TestUpdate` uses a fake build. The real build needs the consent of the owner to the license.
A fake also replaces the start of the service. A test with the real one would have to stop the service first, and with it
the containers of other programs.

The option that keeps messages of the kernel out of the log on the Mac is checked only as an argument.

The program checks isolation at every start of the editor VM with the probe. It does not compare the full engine configuration
or monitor later changes. The tests do not cover every private subnet, browser policies or isolation of cookies
between private windows. A browser uses its existing private session.

The tests check only the arguments for the browser, because a fake replaces the launcher. They do not prove that the window is private.
