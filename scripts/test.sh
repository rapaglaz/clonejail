#!/usr/bin/env bash
#
# Runs the tests with fake commands in parallel groups, because most of their time is waiting.
# t.Parallel is not possible: the tests change the environment of their process.
#
#   scripts/test.sh          all groups
#   scripts/test.sh browser  only this group
#   scripts/test.sh --list   the names of the groups as JSON, for the matrix of ci.yml

set -euo pipefail

# An empty CDPATH keeps cd from searching it and printing the directory.
CDPATH='' cd -- "$(dirname "${BASH_SOURCE[0]}")/.."

# "cli" is everything that the files of the other groups do not contain, also new files, so no test can be missing.
names=(start sessions browser cli)

files_of() {
    case "$1" in
    start) echo internal/cli/fake_test.go ;;
    sessions) echo internal/cli/sessions_test.go ;;
    browser) echo internal/cli/browser_test.go ;;
    cli) echo internal/cli/{fake,sessions,browser}_test.go ;;
    esac
}

# Prints a pattern for go test with the tests of the group. For "cli" these are the tests to skip.
pattern_of() {
    local files tests
    read -r -a files <<<"$(files_of "$1")"
    tests="$(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' "${files[@]}" | paste -sd '|' -)" || return 1
    # An empty pattern would select no test and pass
    [[ -n $tests ]] || return 1
    echo "^($tests)\$"
}

# Without -count=1, Go can reuse an old result after an update of a shell, because it does not see that the program changed.
run() {
    GORACE=atexit_sleep_ms=0 go test -race -count=1 "$@" ./...
}

run_group() {
    local pattern
    pattern="$(pattern_of "$1")" || {
        echo "Cannot find the tests of the group $1" >&2
        return 1
    }
    if [[ $1 == cli ]]; then
        run -skip "$pattern"
    else
        run -run "$pattern"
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
