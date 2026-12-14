#!/bin/sh
# Prints the semver version a build of this tree gets, for -ldflags.
#
#   scripts/version.sh        # 0.1.0 on the tag v0.1.0, else e.g. 0.1.1-dev.4+gabc1234
#
# A clean checkout of a tag vX.Y.Z is the release X.Y.Z. Anything else is a
# pre-release of the next patch, so it sorts after the tag it came from:
# 4 commits past v0.1.0 is 0.1.1-dev.4+gabc1234, and a tag with a
# pre-release of its own (v0.2.0-rc.1) gets .dev.N added (0.2.0-rc.1.dev.4).
# Uncommitted changes add .dirty to the build metadata. With no tag yet it's
# 0.0.0-dev.N, N counting every commit.
#
# Outside a git checkout (a `git archive` export) it reads what git wrote
# into scripts/archive-version when the archive was made, and failing that
# prints 0.0.0-dev. `make VERSION=...` skips this script altogether.
set -eu
cd "$(dirname "$0")/.."

# bump prints the next patch of X.Y.Z, or X.Y.Z-pre.dev when $1 has a
# pre-release. $2 is the number of commits since.
bump() {
	case "$1" in
	*-*) printf '%s.dev.%s' "$1" "$2" ;;
	*)
		major=${1%%.*}
		rest=${1#*.}
		minor=${rest%%.*}
		patch=${rest#*.}
		printf '%s.%s.%s-dev.%s' "$major" "$minor" "$((patch + 1))" "$2"
		;;
	esac
}

# describe turns "v0.1.0-4-gabc1234" (git describe --long) and a dirty
# flag into the version.
describe() {
	desc=$1 dirty=$2
	commit=${desc##*-}        # gabc1234
	rest=${desc%-*}           # v0.1.0-4
	count=${rest##*-}         # 4
	tag=${rest%-*}            # v0.1.0
	tag=${tag#v}
	if [ "$count" = 0 ] && [ -z "$dirty" ]; then
		printf '%s\n' "$tag"
		return
	fi
	printf '%s+%s%s\n' "$(bump "$tag" "$count")" "$commit" "$dirty"
}

if git rev-parse --git-dir >/dev/null 2>&1; then
	dirty=""
	if [ -n "$(git status --porcelain --untracked-files=no 2>/dev/null)" ]; then
		dirty=.dirty
	fi
	if desc=$(git describe --tags --long --match 'v[0-9]*.[0-9]*.[0-9]*' 2>/dev/null); then
		describe "$desc" "$dirty"
	else
		printf '0.0.0-dev.%s+g%s%s\n' "$(git rev-list --count HEAD)" "$(git rev-parse --short HEAD)" "$dirty"
	fi
	exit 0
fi

# git archive fills in scripts/archive-version (see .gitattributes): git
# describe's answer (v0.1.0 on the tag, v0.1.0-4-gabc1234 past it, nothing
# with no tag), then the short commit.
desc=$(sed -n 1p scripts/archive-version 2>/dev/null || true)
commit=$(sed -n 2p scripts/archive-version 2>/dev/null || true)
case "$commit" in *'$Format'*) commit="" ;; esac
case "$desc" in
*'$Format'*) desc="" ;;
esac
case "$desc" in
v[0-9]*-[0-9]*-g[0-9a-f]*) describe "$desc" "" ;;
v[0-9]*) printf '%s\n' "${desc#v}" ;;
*)
	if [ -n "$commit" ]; then
		printf '0.0.0-dev+g%s\n' "$commit"
	else
		echo 0.0.0-dev
	fi
	;;
esac
