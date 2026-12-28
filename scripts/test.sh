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

# Each group writes into its own file, so that its output stays together under its name
logs="$(mktemp -d)"
trap 'rm -rf "$logs"' EXIT

# The groups need about the same time. The last one is everything that the others leave out, so no test can be missing.
names=(A-C D-F G-M N-R rest)
pids=()
for name in "${names[@]}"; do
    if [[ $name == rest ]]; then
        run -skip '^Test[A-R]' >"$logs/$name" 2>&1 &
    else
        run -run "^Test[$name]" >"$logs/$name" 2>&1 &
    fi
    pids+=($!)
done

status=0
for i in "${!names[@]}"; do
    result=passed
    wait "${pids[$i]}" || { result=FAILED status=1; }
    printf '== Tests %s: %s\n' "${names[$i]}" "$result"
    cat "$logs/${names[$i]}"
done
exit "$status"
