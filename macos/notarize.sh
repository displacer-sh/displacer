#!/bin/sh
# Sends signed Mac binaries or an app to Apple's notary service and waits
# for its answer.
#
#   NOTARY_PROFILE=displacer-notary macos/notarize.sh PATH...
#
# NOTARY_PROFILE names credentials saved in the keychain once with
# `xcrun notarytool store-credentials` (see macos/README.md). Each PATH must
# be signed with a Developer ID (macos/sign.sh with SIGN_IDENTITY).
# NOTARY_TIMEOUT is how long to wait for each answer (default 30m): a new
# team's first submissions can take hours.
#
# An app gets its ticket stapled, so it opens without a network check, and
# is zipped next to itself as Displacer.zip for the cask. A bare binary
# can't hold a ticket: Gatekeeper looks it up online the first time it runs.
set -eu

[ "$#" -gt 0 ] || { echo "usage: macos/notarize.sh PATH..." >&2; exit 2; }
[ -n "${NOTARY_PROFILE:-}" ] || { echo "set NOTARY_PROFILE to a notarytool keychain profile" >&2; exit 2; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for p in "$@"; do
	name=$(basename "$p")
	if codesign -dv "$p" 2>&1 | grep -q 'Signature=adhoc'; then
		echo "$p is signed ad hoc: sign it with SIGN_IDENTITY first" >&2
		exit 1
	fi
	zip="$work/$name.zip"
	ditto -c -k --keepParent "$p" "$zip"
	echo "notarizing $name"
	xcrun notarytool submit "$zip" --keychain-profile "$NOTARY_PROFILE" --wait --timeout "${NOTARY_TIMEOUT:-30m}" >"$work/out" 2>&1 || {
		cat "$work/out" >&2
		exit 1
	}
	cat "$work/out"
	grep -q 'status: Accepted' "$work/out" || {
		id=$(sed -n 's/^ *id: //p' "$work/out" | head -1)
		[ -n "$id" ] && xcrun notarytool log "$id" --keychain-profile "$NOTARY_PROFILE" >&2
		exit 1
	}
	case "$p" in
	*.app)
		xcrun stapler staple "$p"
		xcrun stapler validate "$p"
		spctl --assess --type execute --verbose=2 "$p"
		ditto -c -k --keepParent "$p" "$(dirname "$p")/${name%.app}.zip"
		echo "wrote $(dirname "$p")/${name%.app}.zip"
		;;
	esac
done
