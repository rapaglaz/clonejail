# Security

## Security model

Report a vulnerability as described in [SECURITY.md](../SECURITY.md).

Treat the repository, its dependencies and configuration as hostile. Trust the Mac, Apple container,
the local image, the tools in it and other processes of your account.

- The download VM uses nftables to block private network ranges and the ranges for documentation.
  It allows DNS to its configured resolver and public IPv4 traffic. It drops privileges before Git and the package manager run.
  Installation scripts, pnpm hooks and the Bun scanner configured by the repository are disabled.
- In the download VM the root disk is read-only. Only `/work` (20 GB), `/tmp` and the home directory (1 GB each, in the memory
  of the VM) and `/dev/shm` (64 MB) are writable. The output reaches the Mac through a process of another user, which passes on only
  the first 10 MB and the last 4 KB. A shell that waits for the status stays root, but it runs nothing from the repository.
- The second VM runs with `--network none` and `--cap-drop ALL`. The editor and all commands in it run as `node`, and only the
  main process, which forwards the connections, as the user `bridge`. Only the session volume is mounted.
  No Mac directory, SSH agent or host credentials are passed into the VM.
- In this VM `node` can write only to `/work` (20 GB), `/tmp` and the home directory (1 GB each, in the memory of the VM)
  and `/dev/shm` (64 MB). The root disk has no limit, so nothing on it is writable for `node`, and the image has no setuid programs.
  The main process does not belong to `node`, because its output ends in a file on the Mac that has no limit. The editor
  writes its log to a file in the home directory, and clonejail shows it.
  The editor, all programs that it starts and the command that shows its log run with `no_new_privs`.
- Both VMs mount `/work`, `/tmp` and the home directory with `nosuid` and `nodev`. Apple container does the same for `/dev/shm`.
- The kernel of both VMs allows no user namespaces, so `node` cannot become root in a new one. Programs that need them,
  for example the sandbox of Chromium, do not work there.
  The probe checks this limit and the mount options in the editor VM. In the download VM only `mise run isolation` checks them.
- A probe inside the VM runs once before the local ports open. A failed, missing or inconclusive result stops
  startup. The editor must reject a request without the token and accept one with it.
- Two TCP listeners on `127.0.0.1` forward traffic to Unix sockets of the VM. A temporary third listener redirects
  the browser once, so the editor token stays out of the browser arguments. With `--browser none` it does not exist.
- The code of a saved session is hostile too. It is never mounted into a VM with a network again.
- Output of a VM is filtered for control characters and gets a prefix. The editor token is replaced where it appears complete
  in a line. This prevents an accident, not an intention: code in the editor VM can read the token and print it in parts.
- Cleanup checks ownership and confirms removal with a new list before deleting the volume.
  [Tests and limits](guarantees.md) describe what has been verified.

## Known limits

- A vulnerability in the hypervisor, VM kernel, container runtime, image or browser can break isolation.
  The editor VM has no seccomp filter, because Apple container has no option for it.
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
- clonejail stops a download after 20 minutes, but not when clonejail itself was killed or crashed. Then the VM runs with its
  network until `clonejail clean`.
- Each session can use up to 20 GB on the Mac. The caches of npm and Bun are on the same volume during the download. They are
  deleted at the end, but the file of the volume on the Mac does not become smaller.
- Code in the editor VM can delete the socket of the editor. New connections then fail, and the VM does not end with
  the editor. Ctrl+C still ends the session.
- In the editor VM the permissions of the files protect the root disk. A read-only disk is not possible, because Apple container
  reaches the published sockets only there. Code that becomes root in this VM can fill the disk of the Mac.
- More than 1 GB in `/tmp` or in the home directory of the editor VM is an error. Both use the 4 GB memory of the VM.
- The firewall of the download VM cannot detect a redirect to the Mac from a public address. Do not create one with
  `container system dns create --localhost`.
- After SIGKILL a process `container exec` can stay as long as the VM. `clonejail clean` removes the VM, and the process ends with it.
- While the terminal is stopped, for example with Ctrl+S, a message of clonejail itself waits for Ctrl+Q. If it writes one before the end
  of the session, for example a warning, it cannot remove the VM until then, also after SIGTERM. The log of the VM alone does not
  keep the VM.
- Unsaved changes in the browser are lost at Ctrl+C. Save the files first.
- An `unknown` session keeps its code, but `open` refuses it. What happens with it is your decision.
- Avoid concurrent image builds because they share the Apple builder. Only `clonejail clean` deletes [images](usage.md#old-images).
  If another version of clonejail starts a session with an old image in the moment of its deletion, the start fails. Saved code is kept.
  With `clean --all` this can happen with the current image too. A session looks for the image after it took its lock, and from then on
  `clean` keeps this image. Only a `clean` that decided just before the lock can still delete the image after this look.
  The same can happen while `open` of another version removes a VM that a crash left, because this VM can have another image.
