#!/bin/sh
# Prints the text for a release: its part of CHANGELOG.md. Fails if the tag is not
# the version in openwrt/name, or the changelog has no finished part for it.
#
# usage: openwrt/release-notes.sh <tag> <web address of the repo>
set -eu

here=$(cd "$(dirname "$0")" && pwd)
. "$here/name"
[ "$1" = "v$VERSION" ] || { echo "the tag is $1, but openwrt/name says $VERSION" >&2; exit 1; }
heading=$(grep "^## $VERSION " "$here/../CHANGELOG.md") || { echo "CHANGELOG.md has no part for $VERSION" >&2; exit 1; }
case $heading in
	*"not released"*) echo "CHANGELOG.md still says that $VERSION is not released" >&2; exit 1 ;;
esac
# Links to files in the repo do not work on the releases page as they are.
awk -v h="$heading" '$0 == h { on = 1; next } /^## / { on = 0 } on' "$here/../CHANGELOG.md" |
	sed -E "s#\]\(([A-Za-z][A-Za-z0-9_./-]*(\#[a-z-]*)?)\)#](${2}/blob/$1/\1)#g"
echo
echo "To install it, see [installation]($2/blob/$1/README.md#installation)."
