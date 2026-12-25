---
name: prove-guarantee
description: Checks that a test of clonejail really fails without the protection it covers. Use after adding or changing a guarantee, a protection or its test, and before the merge of such a change.
---

# Prove a guarantee

A green test proves nothing until it was red for the right reason. Remove one protection in a copy of the
repository and look at how its test fails. Never edit the working tree for this.

## Steps

Run the commands from the root of the repository.

1. Find the row in `docs/guarantees.md`, its test and the code of the protection. Without a named guarantee,
   take those that the diff against `main` touches.
2. Make a new copy for each defect. It contains the uncommitted changes too. Remove `.git` from it, because in a
   linked worktree this is a file that leads Git back to the real repository.

   ```sh
   copy="$(mktemp -d)" && cp -R ./. "$copy/" && rm -rf "$copy/.git" && echo "$copy"
   ```

3. Run the test in the copy before the defect. It must be listed as `--- PASS`. A skipped test or
   `no tests to run` is no control.

   ```sh
   (cd "$copy" && GORACE=atexit_sleep_ms=0 go test -race -count=1 -timeout 3m -run '^TestName$' -v ./internal/cli)
   ```

4. Remove only this protection, with the smallest possible edit. Show it with `diff -ru internal "$copy/internal"`.
   An empty diff means that the edit failed.
5. Run the same command again, write the output to a file and read the first message of each failed subtest.
   Without the protection a session can run on until its own limit, about a minute for each subtest. Run slow
   subtests side by side, each in its own copy, with `-run '^TestName$/^subtest$'`.
6. Delete the copy. After a timeout, look for processes of the test that still run.

## Result

| Observation | Verdict |
| --- | --- |
| The test fails and its message fits the removed protection | Proven |
| The test passes | Not proven. The test has a gap, or another protection covers the case. Find out which |
| The build fails, a port is in use, `-timeout` stops the test, or another assertion fails | No result. Correct the defect and repeat |

- `context deadline exceeded` can be the limit of the program and hide the reason. Look at the listed calls of the fake:
  a `volume create` that must not happen is a proof, the limit alone is none.
- Before the verdict "Not proven", run all tests in the copy, because another one can notice the defect.
- For a race, repeat with `-count=20` and a longer timeout, and report how often it failed. If it is rarely red,
  the test is too weak.
- A test that something is absent needs a control that the step before really ran.
- A scenario without an assertion is not covered, even if it runs.

## Real VMs

- A change in `image/` changes the name of the image, so the test stops because the image is missing. This is no
  result. Never build the image for this. Check that the test has a positive control instead, and report the limit.
- For a protection in the VM options, ask the owner first, because a VM then runs without it. Run one test at a
  time with `-tags apple`, and confirm afterwards that no container or volume of the test is left.

## Report

One line per guarantee: the removed protection, the test, the message of the failure, the verdict, and whether a fake
or a real VM was used. Name each row in `docs/guarantees.md` that promises more than its test checks.

For each guarantee that is not proven, add the concrete failure that stays unnoticed, the file and line of the
protection, and a proposed test. Do not weaken the guarantee without the agreement of the owner.
