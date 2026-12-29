# Contributing

The features are complete. Fixes, tests and corrections of the documentation are welcome.
Open an issue before a larger change. Report a vulnerability as described in [SECURITY.md](SECURITY.md).

## Setup

You need the setup of the [README](README.md#run). The versions of the tools are in `mise.toml`.

```sh
mise install
mise run check
```

| Task | Effect |
| --- | --- |
| `mise run check` | Build the program, static checks and tests with fake commands. CI runs its parts `build`, `lint` and `test` in separate jobs |
| `mise run test browser` | Run one group of the tests, for example the one that failed in CI. Without a name it runs all groups |
| `mise run isolation` | Test the existing image in real Apple VMs. Necessary after changes of the image, VM options, forwarding or cleanup |
| `mise run fmt` | Format Go and shell files |
| `mise run changelog:preview` | Print the notes of the next release |

A change of a file in `image/` changes the name of the image. Build it with `mise run build` and `./dist/clonejail update`,
after you have read the license of VS Code Server. CI cannot accept the license, so it never builds the image.

`mise run isolation` requires the current local image, a running service, the default Apple bridge at `192.168.64.1`,
Python 3, GitHub, GitLab, Codeberg and the npm registry. It does not build the image or open a browser.

Without `fish` on the Mac the test of its completion is skipped.

## Changes

- Use only the standard library of Go. A tool against hostile dependencies has none.
- Describe a concrete failure before you add a protection, and add a test that fails without it.
  [docs/guarantees.md](docs/guarantees.md) lists each guarantee with its test.
- Commits and titles of pull requests follow [Conventional Commits](https://www.conventionalcommits.org).
  Pull requests are squashed, so the title of a `feat`, `fix`, `perf` or `docs` becomes a line in the changelog.

## Releases

Only the owner releases. The merge of a release pull request publishes the version, any other merge publishes nothing.

1. On an up-to-date `main`, run `mise run release:prepare`. It runs `mise run isolation`, computes the version from the
   commits, adds the changes to `CHANGELOG.md` and opens a pull request. To set the version, add it, for example `v0.2.0`.
2. Squash and merge this pull request after CI is green. Merge no other pull request before, because the tests in
   real VMs belong to the commit before it.
3. The Release workflow runs the checks again, creates the tag and publishes the release with the program for Apple silicon.

If the workflow fails before the release exists, run the failed job again. Correct a broken release with a new version.
A release contains only the program, never the image.
