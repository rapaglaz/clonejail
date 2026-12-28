#!/usr/bin/env bash
#
# Runs the tests with fake commands in five processes, because most of their time is waiting.
# t.Parallel is not possible: the tests change the environment of their process.

set -euo pipefail

# An empty CDPATH keeps cd from searching it and printing the directory.
CDPATH='' cd -- "$(dirname "${BASH_SOURCE[0]}")/.."

# Without -count=1, Go can reuse an old result after an update of a shell, because it does not see that the program changed.
run() {
    GORACE=atexit_sleep_ms=0 go test -race -count=1 "$@" ./...
}

# Compile once, so that the five processes find the result in the cache
run -run '^$' >/dev/null

# The groups need about the same time. The last one is everything that the others leave out, so no test can be missing.
pids=()
for group in A-C D-F G-M N-R; do
    run -run "^Test[$group]" &
    pids+=($!)
done
run -skip '^Test[A-R]' &
pids+=($!)

status=0
for pid in "${pids[@]}"; do
    wait "$pid" || status=1
done
exit "$status"
