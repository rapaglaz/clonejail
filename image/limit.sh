#!/bin/sh
#
# Passes on the first bytes of the input. It reads the rest too, because a closed pipe would stop the program that writes.
# Usage: limit.sh <bytes>

set -eu

# Without stdbuf, head would keep the progress of a download until its buffer is full
stdbuf -o0 head -c "$1"
if [ "$(head -c 1 | wc -c)" -gt 0 ]; then
    printf '\nCLONEJAIL_SKIPPED the rest of the output, because it is longer than %s bytes\n' "$1"
    cat >/dev/null
fi
