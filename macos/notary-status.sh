#!/bin/sh
# Reports Apple's answer for the binaries macos/notarize.sh submitted
# without waiting: each line of FILE is "NAME ID".
#
#   NOTARY_PROFILE=displacer-notary macos/notary-status.sh FILE
#
# Exits 0 when every one is Accepted, 1 when one is Invalid or Rejected (its
# log is printed), and 2 while one is still In Progress.
set -eu

[ "$#" -eq 1 ] || { echo "usage: macos/notary-status.sh FILE" >&2; exit 2; }
[ -n "${NOTARY_PROFILE:-}" ] || { echo "set NOTARY_PROFILE to a notarytool keychain profile" >&2; exit 2; }
[ -s "$1" ] || { echo "$1 lists no submissions" >&2; exit 2; }

rc=0
while read -r name id; do
	[ -n "$id" ] || continue
	out=$(xcrun notarytool info "$id" --keychain-profile "$NOTARY_PROFILE" ${NOTARY_KEYCHAIN:+--keychain "$NOTARY_KEYCHAIN"} 2>&1) || {
		printf '%s: notarytool failed:\n%s\n' "$name" "$out" >&2
		exit 2
	}
	status=$(printf '%s\n' "$out" | sed -n 's/^ *status: //p' | head -1)
	echo "$name: ${status:-unknown}"
	case "$status" in
	Accepted) ;;
	"In Progress") [ "$rc" -eq 1 ] || rc=2 ;;
	*)
		xcrun notarytool log "$id" --keychain-profile "$NOTARY_PROFILE" ${NOTARY_KEYCHAIN:+--keychain "$NOTARY_KEYCHAIN"} >&2 || true
		rc=1
		;;
	esac
done <"$1"
exit "$rc"
