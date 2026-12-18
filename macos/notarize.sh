#!/bin/sh
# Sends signed Mac binaries or an app to Apple's notary service.
#
#   NOTARY_PROFILE=displacer-notary macos/notarize.sh PATH...
#
# NOTARY_PROFILE names credentials saved in the keychain once with
# `xcrun notarytool store-credentials`, looked up in NOTARY_KEYCHAIN when
# that's set (CI's own keychain) and the default keychain otherwise. Each PATH must
# be signed with a Developer ID (macos/sign.sh with SIGN_IDENTITY).
# NOTARY_TIMEOUT is how long to wait for each answer (default 30m): a new
# team's first submissions can take hours.
#
# An app waits for Apple's answer, gets its ticket stapled, so it opens
# without a network check, and is zipped next to itself as Displacer.zip for
# the cask. A bare binary can't hold a ticket: Gatekeeper looks it up online
# the first time a downloaded copy runs. So a binary is only submitted, and
# the release goes on while Apple checks it. Each binary's submission ID is
# added to NOTARY_LOG (if set) as "NAME ID"; macos/notary-status.sh reads it.
# NOTARY_WAIT=1 waits for binaries too.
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
	case "$p" in
	*.app) ;;
	*)
		if [ "${NOTARY_WAIT:-0}" != 1 ]; then
			echo "submitting $name"
			xcrun notarytool submit "$zip" --keychain-profile "$NOTARY_PROFILE" ${NOTARY_KEYCHAIN:+--keychain "$NOTARY_KEYCHAIN"} >"$work/out" 2>&1 || {
				cat "$work/out" >&2
				exit 1
			}
			id=$(sed -n 's/^ *id: //p' "$work/out" | head -1)
			[ -n "$id" ] || { cat "$work/out" >&2; echo "no submission ID for $name" >&2; exit 1; }
			echo "submitted $name: $id"
			[ -z "${NOTARY_LOG:-}" ] || echo "$name $id" >>"$NOTARY_LOG"
			continue
		fi
		;;
	esac
	echo "notarizing $name"
	xcrun notarytool submit "$zip" --keychain-profile "$NOTARY_PROFILE" ${NOTARY_KEYCHAIN:+--keychain "$NOTARY_KEYCHAIN"} --wait --timeout "${NOTARY_TIMEOUT:-30m}" >"$work/out" 2>&1 || {
		cat "$work/out" >&2
		exit 1
	}
	cat "$work/out"
	grep -q 'status: Accepted' "$work/out" || {
		id=$(sed -n 's/^ *id: //p' "$work/out" | head -1)
		[ -n "$id" ] && xcrun notarytool log "$id" --keychain-profile "$NOTARY_PROFILE" ${NOTARY_KEYCHAIN:+--keychain "$NOTARY_KEYCHAIN"} >&2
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
