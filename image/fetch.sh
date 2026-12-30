#!/bin/sh
# Usage: fetch.sh [--no-install] <url> [<ref> <branch>], both for a pull or merge request.
# The destination is fixed and the volume is new.
set -eu

install=yes
if [ "$1" = --no-install ]; then
    install=no
    shift
fi

cd /work
safe_git() {
    GIT_TERMINAL_PROMPT=0 git -c core.hooksPath=/dev/null -c protocol.allow=never \
        -c protocol.https.allow=always "$@"
}
safe_git clone --no-recurse-submodules -- "$1" repo
cd repo

# A clone does not contain the code of a pull request from a fork. The server keeps it in a ref of the target repository.
if [ -n "${2:-}" ]; then
    # -C: the default branch can have the same name, and Git does not fetch into the current branch
    safe_git fetch --no-recurse-submodules -- origin "$2"
    # ^0: without it, Git refuses the name when the repository has a tag FETCH_HEAD
    safe_git switch --no-recurse-submodules --no-track -C "$3" FETCH_HEAD^0
fi

# Without a message, the empty directories would look like a mistake in the repository. 160000 is the mode of a submodule.
# The file .gitmodules proves nothing, because it can be left over or missing.
if safe_git ls-files --stage | grep -q '^160000 '; then
    echo "CLONEJAIL_SKIPPED submodules are not downloaded, their directories are empty"
fi

if [ "$install" = no ]; then
    echo "CLONEJAIL_SKIPPED --no-install, only the code was downloaded"
    exit 0
fi

# The root disk is read-only and the home directory is in memory, so the caches need the volume. An installation in the
# editor VM has no network, but pnpm can use its own store there, so that one stays.
cache=/work/.cache
export XDG_CACHE_HOME="$cache" npm_config_cache="$cache/npm" BUN_INSTALL_CACHE_DIR="$cache/bun"

# The code can be inspected without its dependencies, so only missing code ends with an error
attempt() {
    "$@" || echo "CLONEJAIL_SKIPPED the installation of the dependencies failed, only the code is complete"
}

# A scanner from bunfig.toml runs even with --ignore-scripts. A .env file can change the installation.
# hoisted: code for the isolated layout normally works in the flat one too, but not the other way round.
install_bun() {
    attempt bun install --ignore-scripts --no-env-file --config=/dev/null --linker=hoisted "$@"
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

# A package can contain directories without the permission to write. A cache that stays must not delete the code.
if [ -e "$cache" ]; then
    { chmod -R u+rwX "$cache" && rm -rf "$cache"; } ||
        echo "CLONEJAIL_SKIPPED the cache of the package manager could not be deleted, it uses space of the session"
fi
