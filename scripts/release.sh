#!/bin/sh
# Prepares a release: writes CHANGELOG.md for the new version with git-cliff, commits it and tags that commit.
# Pushing the tag publishes the release on GitHub (.github/workflows/release.yml).
set -eu

fail() {
  echo "release: $*" >&2
  exit 1
}

[ $# -eq 1 ] && printf '%s\n' "$1" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' ||
  { echo "usage: scripts/release.sh vX.Y.Z" >&2; exit 2; }
version=$1

cd "$(git rev-parse --show-toplevel)"
command -v git-cliff > /dev/null || fail "git-cliff isn't installed: see https://git-cliff.org/docs/installation"
[ "$(git symbolic-ref --quiet --short HEAD)" = main ] || fail "check out main first"
[ -z "$(git status --porcelain)" ] || fail "commit or stash your changes first"
! git rev-parse -q --verify "refs/tags/$version" > /dev/null || fail "$version already exists"

last=$(git describe --tags --abbrev=0 --match 'v[0-9]*' 2> /dev/null || true)
if [ -n "$last" ]; then
  [ "$(printf '%s\n%s\n' "$last" "$version" | sort -V | tail -n 1)" = "$version" ] ||
    fail "$version isn't newer than the last release, $last"
  [ -n "$(git rev-list "$last..HEAD")" ] || fail "no commits since $last"
fi

git cliff --tag "$version" --output CHANGELOG.md
git add CHANGELOG.md
git commit --quiet --message "Release $version"
git tag --annotate "$version" --message "$version"
echo "Tagged $version. Publish it with: git push origin main $version"
