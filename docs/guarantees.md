# Guarantees

What clonejail must guarantee, and where `pre-clonejail` tested it. A scenario is a Go test, or a section of a shell test in
quotes. The new test can look different, but it has to cover the same case.

**Planned** means that nothing protects you yet. **Works** needs a test that fails without the protection.

| Guarantee | Scenario in `pre-clonejail` | Stage | State |
| --- | --- | --- | --- |
| Unknown commands and options are refused | `cli_test.sh`, new: `TestWrongArguments` | 1 | Works |
| **State and containers** | | | |
| Only safe names and `https://` URLs are accepted | `TestNameFromURL`, `cli_test.sh` | 2 | Planned |
| Output of a VM cannot control the terminal | `TestSanitize` | 2 | Planned |
| A killed command leaves no half-written state | `TestPutReplacesTheFile`, `TestCreateIsAllOrNothing`, `TestDeleteLeavesNoHalfRepository` | 2 | Planned |
| One command at a time changes a repository | `TestLock`, `TestLockOfADeletedRepository` | 2 | Planned |
| Containers and volumes of somebody else are never used or removed | `TestResourceNames`, `TestResourceLists`, `cli_test.sh` | 2 | Planned |
| A command that hangs has a limit, also with an open output | `TestReadIsLimitedWithAnOpenOutput` | 2 | Planned |
| A cleanup has one limit in total, and Ctrl+C does not end it | `TestCleanupHasOneBudget`, `TestSecondInterruptDoesNotEndTheCleanup` | 2 | Planned |
| A removal counts only when a new list confirms it | `cli_test.sh` | 2 | Planned |
| A failed list or a stopped service means unknown, not stopped | `cli_test.sh`, "Damaged state" | 2 | Planned |
| `stop` and `kill` during another command remove its containers, change no state and no volume, and fail | New | 2 | Planned |
| **Image and isolation** | | | |
| The license of VS Code Server is never accepted silently | `cli_test.sh` | 3 | Planned |
| The download runs no code of the repository | `TestIsolation` | 3 | Planned |
| The download does not reach private networks or the Mac | `TestIsolation` | 3 | Planned |
| An incomplete download never starts | "What an interrupted clone or kill leaves behind", "SIGKILL" | 3 | Planned |
| The VM has no network, privileges, directories or credentials of the Mac | `TestIsolation` | 3 | Planned |
| Only a VM with exactly the expected configuration is accepted | `TestInspectFindings`, `testLooseOptions` | 3 | Planned |
| A missing field or no answer is unclear, not isolated | "No answer is not a bad configuration: nothing is opened, and nothing is taken away by run and shell" | 3 | Planned |
| A probe without a clear answer proves nothing | "A probe without a clear answer proves nothing" | 3 | Planned |
| `check` has a limit, and stops a VM that is not isolated | `TestCheckHasALimit`, `testFailedCheck` | 3 | Planned |
| A failed or interrupted start leaves no VM, or says that it may still run | `cli_test.sh` | 3 | Planned |
| **Editor** | | | |
| Only the VM that passed the verification of its own start opens | `testVerifiedVM`, "Nobody opens a VM whose verification is not done" | 4 | Planned |
| The configuration is checked again before a VM reopens | "A running VM with a bad configuration" | 4 | Planned |
| The ports listen only on `127.0.0.1` | New, `TestIsolation` only connects to that address | 4 | Planned |
| Only the own port forwarding is ended, and it is never forgotten | `TestForwarderIsNotForgotten`, `TestNewForwarderIsNotForgotten`, `TestFailedRemovalClosesForwarder` | 4 | Planned |
| The port forwarding does not keep the lock | `TestForwarderDoesNotKeepTheLock` | 4 | Planned |
| Every repository has its own browser data, deleted only after the browser ended | `TestFindBrowser`, `TestBrowserDataSurvivesAFailedPs`, `TestOpenBrowserSurvivesAnError` | 4 | Planned |
| The token of the editor is not in the process list | `cli_test.sh` | 4 | Planned |

A different result than in `pre-clonejail` is wanted in one case: a port forwarding with a relative directory is not recognized as our own.
