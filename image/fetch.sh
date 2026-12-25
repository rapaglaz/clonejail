#!/bin/sh
# Usage: fetch.sh <url>. The destination is fixed and the volume is new.
set -eu

cd /work
GIT_TERMINAL_PROMPT=0 git -c core.hooksPath=/dev/null -c protocol.allow=never \
    -c protocol.https.allow=always clone --no-recurse-submodules -- "$1" repo
cd repo

# The code can be inspected without its dependencies, so only a failed clone ends with an error
attempt() {
    "$@" || echo "CLONEJAIL_SKIPPED the installation of the dependencies failed, only the code is complete"
}

# A scanner from bunfig.toml runs even with --ignore-scripts. A .env file can change the installation.
# Only the linker is read from bunfig.toml, because code can depend on the layout of node_modules.
install_bun() {
    for linker in hoisted isolated; do
        if grep -Eqs "^[[:space:]]*linker[[:space:]]*=[[:space:]]*[\"']${linker}[\"']" bunfig.toml; then
            set -- "$@" "--linker=$linker"
        fi
    done
    attempt bun install --ignore-scripts --no-env-file --config=/opt/clonejail/bunfig.toml "$@"
}

# allow-git=none: an .npmrc of the repository can name another program as "git"
if [ -f pnpm-lock.yaml ]; then
    attempt pnpm install --frozen-lockfile --ignore-scripts --ignore-pnpmfile
elif [ -f package-lock.json ] || [ -f npm-shrinkwrap.json ]; then
    attempt npm ci --ignore-scripts --allow-git=none --no-audit --no-fund
elif [ -f bun.lock ] || [ -f bun.lockb ]; then
    install_bun --frozen-lockfile
elif [ -f yarn.lock ]; then
    echo "CLONEJAIL_SKIPPED Yarn is not supported, only the code was downloaded"
elif [ ! -f package.json ]; then
    echo "CLONEJAIL_SKIPPED no package.json"
elif grep -q '"packageManager"[[:space:]]*:[[:space:]]*"bun@' package.json; then
    install_bun
elif grep -q '"packageManager"[[:space:]]*:[[:space:]]*"pnpm@' package.json || [ -f pnpm-workspace.yaml ]; then
    attempt pnpm install --no-frozen-lockfile --ignore-scripts --ignore-pnpmfile
else
    attempt npm install --ignore-scripts --allow-git=none --no-audit --no-fund
fi
