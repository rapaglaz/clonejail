# Security policy

## Report a vulnerability

Use **Report a vulnerability** in the Security tab of this repository. The report stays private. Do not open a public issue.

Describe the version (`clonejail --version`), the version of macOS and of Apple container, the steps and the result.
Do not attach credentials or the token of an editor.

Only the latest release gets fixes. This is a personal project, so there is no guaranteed time for an answer.

## What is a vulnerability

A case where one of the [tested guarantees](docs/guarantees.md) or the [security model](docs/security.md#security-model) does not hold.
For example, code of a repository runs in a VM with a network, reaches the Mac or its files, or clonejail deletes saved code
without the answer `y`.

The [known limits](docs/security.md#known-limits) are not vulnerabilities of clonejail. Report a problem of macOS, Apple container,
VS Code or the browser to its vendor.
