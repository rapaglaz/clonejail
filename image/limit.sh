#!/bin/sh
#
# Passes on the first bytes of the input and the last 4 KB, because the end has the reason of a failure. It reads all of it,
# because a closed pipe would stop the program that writes.
# Usage: limit.sh <bytes>

set -eu

# Without stdbuf, head would keep the progress of a download until its buffer is full
stdbuf -o0 head -c "$1"
if [ "$(head -c 1 | wc -c)" -gt 0 ]; then
    printf '\nCLONEJAIL_SKIPPED a part of the output, because it is longer than %s bytes. The end follows:\n' "$1"
    tail -c 4096
fi
