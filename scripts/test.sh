#!/usr/bin/env bash
#
# Runs the tests with fake commands in parallel groups, because most of their time is waiting.
# t.Parallel is not possible: the tests change the environment of their process.
#
#   scripts/test.sh          all groups
#   scripts/test.sh A-C      only this group
#   scripts/test.sh --list   the names of the groups as JSON, for the matrix of ci.yml

set -euo pipefail

# An empty CDPATH keeps cd from searching it and printing the directory.
CDPATH='' cd -- "$(dirname "${BASH_SOURCE[0]}")/.."

# First letters of the tests. The groups need about the same time.
# "rest" is everything that the others leave out, so no test can be missing.
letters=(A-C D-F G-O)
names=("${letters[@]}" rest)

# Without -count=1, Go can reuse an old result after an update of a shell, because it does not see that the program changed.
run() {
    GORACE=atexit_sleep_ms=0 go test -race -count=1 "$@" ./...
}

run_group() {
    if [[ $1 == rest ]]; then
        run -skip "^Test[$(printf %s "${letters[@]}")]"
    else
        run -run "^Test[$1]"
    fi
}

# Reports the end of a group at once, so that the log shows that the groups run at the same time
report_group() {
    local result=passed
    run_group "$1" >"$logs/$1" 2>&1 || result=FAILED
    echo "Tests $1: $result after $((SECONDS - start)) s"
    [[ $result == passed ]]
}

if [[ $# -gt 1 ]]; then
    echo "Usage: scripts/test.sh [--list | group]" >&2
    exit 2
fi

if [[ ${1-} == --list ]]; then
    list="$(printf '"%s",' "${names[@]}")"
    echo "[${list%,}]"
    exit
fi

if [[ $# -eq 1 ]]; then
    for name in "${names[@]}"; do
        if [[ $name == "$1" ]]; then
            run_group "$name"
            exit
        fi
    done
    # A wrong name would select no test and pass
    echo "Unknown group: $1. Groups: ${names[*]}" >&2
    exit 2
fi

# Compile once, so that the processes find the result in the cache
run -run '^$' >/dev/null

# Each group writes into its own file, so that the output of a failure stays together
logs="$(mktemp -d)"
trap 'rm -rf "$logs"' EXIT

echo "Running ${#names[@]} groups of tests in parallel: ${names[*]}"
start=$SECONDS
pids=()
for name in "${names[@]}"; do
    report_group "$name" &
    pids+=($!)
done

status=0
for i in "${!names[@]}"; do
    wait "${pids[$i]}" && continue
    status=1
    printf '\n== Output of the tests %s\n' "${names[$i]}"
    cat "$logs/${names[$i]}"
done
exit "$status"
