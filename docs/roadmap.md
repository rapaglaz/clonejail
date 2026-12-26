# Roadmap

Ideas in the order of their priority. An entry is not a promise and not an approval: the features are complete,
so the owner decides about each one before the work starts.

## 1. Limit the root disk of a VM

**Failure:** only `/work` has a size limit of 20 GB. The root disk of a VM can grow up to about 500 GB in Apple container 1.8.0,
so hostile code can fill the disk of the Mac.

**Idea:** a read-only root file system in the editor VM, with small `tmpfs` mounts for the paths that need writes.

**Open questions:**

- Does Apple container 1.8.0 support a read-only root and `tmpfs` together with `--publish-socket`?
- Which paths need writes? An empty `tmpfs` on `/home/node` would hide the VS Code Server in `/home/node/.vscode-server`.
- Can the download VM get a limit too? It needs space for the caches of the package managers.

**Done when:** a test in a real VM fails to fill the root disk, and the editor, the terminal and `npm rebuild` still work.

**Version:** a `fix` for a patch release, if nothing changes for the user. The candidate is 0.4.2.

## 2. Report what can run automatically

**Failure:** before the code leaves clonejail, for example for the Mac or an AI agent, nothing shows what starts on its own there.

**Idea:** a script in the editor VM lists the findings after the isolation check and before the ports open. It covers
installation scripts, tasks of the editor, configuration of AI agents and Git hooks.

**Rules:**

- It only reads files. It never runs code of the repository, and it does not call Git, because the configuration of a repository can start programs.
- It does not follow symbolic links and has limits for size, number of files and time.
- A file that cannot be read is reported as not checked.
- It gives no score and no "OK". No finding does not mean that the code is safe.
- A failure of the report is a warning. Only the isolation check can stop the session.

**Done when:** tests cover a hostile repository with links, special files, damaged JSON and line breaks in file names.

**Version:** a `feat`, so a minor release. The candidate is 0.5.0.
