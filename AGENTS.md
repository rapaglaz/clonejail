# Instructions for AI coding agents

`clonejail` will run hostile repositories on the owner's Mac. A mistake here removes a security boundary without any visible
symptom. Read "Security model" in `README.md` and `docs/guarantees.md` first.

## Commands

- `mise run check`: build, format, `go vet` and unit tests. It starts no VM, so green checks do not prove the isolation.
- `mise run fmt`: formats the code.
- `mise run changelog:preview`: notes of the next release. It needs at least one commit.

`main.go` only starts the package `internal/cli`.

## Complexity

The predecessor `pre-clonejail` doubled in two days with almost no new feature. So:

- One person must be able to review the whole program.
- A protection is added only when a hostile repository or ordinary use can really do harm without it. Write down that
  scenario first. Everything else becomes a known limit in `README.md`.
- Prefer to remove a behavior instead of adding a mechanism for it.
- Nothing for the future: no interface for other engines, no option or helper that nobody uses yet.
- Simpler must not mean weaker. A guarantee in `docs/guarantees.md` goes away only by a decision of the owner.

## Rules

- Only the standard library of Go: a tool against hostile dependencies has none.
- Apple container is the only engine. A Dockerfile is just the format of the image.
- No answer, an error or a missing field means "unknown", never "stopped" and never "isolated".
- `pre-clonejail` is a source to read. Take a function together with its test, in the stage that needs it.
- A guarantee becomes "works" in `docs/guarantees.md` only together with a test that fails without it. Say whether that test uses
  a fake or a real VM.
- The help shows only commands that work.
- Comments, names and commit messages are in English, commits follow Conventional Commits.
