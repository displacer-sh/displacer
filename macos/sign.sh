#!/bin/sh
# Signs Mac binaries and app bundles.
#
#   SIGN_IDENTITY=… macos/sign.sh PATH...
#
# With SIGN_IDENTITY set (a Developer ID Application certificate's name or
# SHA-1, as `security find-identity -v -p codesigning` lists it), each path
# is signed with the hardened runtime and a secure timestamp, which
# notarization requires. Without it, each is signed ad hoc, which is enough
# to run on the Mac that built it. Sign a bundle's helpers before the bundle.
set -eu

[ "$#" -gt 0 ] || { echo "usage: macos/sign.sh PATH..." >&2; exit 2; }

for p in "$@"; do
	if [ -n "${SIGN_IDENTITY:-}" ]; then
		codesign --force --options runtime --timestamp --sign "$SIGN_IDENTITY" "$p"
		codesign --verify --strict --verbose=1 "$p"
	else
		codesign --force --sign - "$p"
	fi
done
