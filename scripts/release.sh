#!/usr/bin/env bash
#
# Prepares a release. The merge of its pull request publishes it through .github/workflows/release.yml.
#
# On an up-to-date main: tests the image in real VMs, which CI cannot do, adds the changes to CHANGELOG.md with
# git-cliff on the branch chore/release-vX.Y.Z, commits, pushes the branch and opens a pull request.
# Without a version, git-cliff computes it (cliff.toml, [bump]).
#
# Usage: mise run release:prepare [vX.Y.Z]

set -euo pipefail

# An empty CDPATH keeps cd from searching it and printing the directory.
CDPATH='' cd -- "$(dirname "${BASH_SOURCE[0]}")/.."

fail() {
    echo "release: $1" >&2
    exit 1
}

[[ "$(git branch --show-current)" == main ]] || fail "Run this on main."
[[ -z "$(git status --porcelain)" ]] || fail "The working tree has changes; commit or stash them first."
git fetch --quiet --tags origin
[[ "$(git rev-parse HEAD)" == "$(git rev-parse origin/main)" ]] ||
    fail "main differs from origin/main; run git pull --ff-only first."

version="${1:-}"
if [[ -z "$version" ]]; then
    version="$(git cliff --bumped-version 2>/dev/null)" ||
        fail "git-cliff could not compute the next version; run mise run changelog:preview for details."
    # git-cliff returns the latest tag when no commit since then raises the version.
    if [[ "$version" == "$(git describe --tags --abbrev=0 2>/dev/null || true)" ]]; then
        fail "No releasable commits since $version."
    fi
fi
[[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "Expected a version like v0.1.0, got: $version"
if git rev-parse -q --verify "refs/tags/$version" >/dev/null; then
    fail "The tag $version exists already."
fi

# Before the tests in the VMs, because they take minutes
branch="chore/release-$version"
if git show-ref --verify --quiet "refs/heads/$branch"; then
    fail "The branch $branch exists already."
fi
remote="$(git ls-remote --heads origin "refs/heads/$branch")"
[[ -z "$remote" ]] || fail "The branch $branch exists already on origin."

mise run isolation

git switch --quiet -c "$branch"
git cliff --unreleased --tag "$version" --prepend CHANGELOG.md
git add CHANGELOG.md
git commit --quiet -S -m "chore(release): $version"
git push --quiet -u origin "$branch"
gh pr create --base main --head "$branch" --title "chore(release): $version" \
    --body "This PR adds the changes of $version to CHANGELOG.md. The squash merge creates the tag and the GitHub release with the program. The tests in real VMs passed on the commit before this one, so merge no other pull request before."
echo "Squash and merge the pull request after CI is green. The merge publishes $version."
