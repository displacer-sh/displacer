#!/bin/sh
# Builds the macOS app into bin/Displacer.app with the Swift Package Manager
# alone (no Xcode project). It's signed ad hoc, or with SIGN_IDENTITY's
# Developer ID when that's set (see macos/sign.sh).
#
#   macos/build.sh [--bundle-cli] [version]
#
# --bundle-cli copies bin/displacer into the app (Contents/Helpers), so the
# app carries its own daemon. Without it the app uses the displacer next to
# it (bin/displacer), then ~/.local/bin, then PATH.
set -eu

bundle_cli=0
if [ "${1:-}" = "--bundle-cli" ]; then bundle_cli=1; shift; fi
version="${1:-$(cd "$(dirname "$0")/.." && scripts/version.sh)}"
case "$version" in v*) version="${version#v}" ;; esac
# CFBundleVersion wants digits and dots; keep a describe string readable
# in the short version and fall back to 0 for the build number.
build_number=$(printf '%s' "$version" | grep -oE '^[0-9]+\.[0-9]+(\.[0-9]+)*' || echo 0)

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/.." && pwd)
app="$root/bin/Displacer.app"

swift build --package-path "$here" -c release
bin_path="$(swift build --package-path "$here" -c release --show-bin-path)"
exe="$bin_path/Displacer"

rm -rf "$app"
mkdir -p "$app/Contents/MacOS"
cp "$exe" "$app/Contents/MacOS/Displacer"
mkdir -p "$app/Contents/Resources"
cp "$here/AppIcon.icns" "$app/Contents/Resources/AppIcon.icns"
# SwiftPM's resource bundle (the poster face and its licence), where
# Poster.swift looks for it in an app.
cp -R "$bin_path/Displacer_Displacer.bundle" "$app/Contents/Resources/"
# The window's UI (the NewUI default), built by `npm -w ui run build`.
if [ -f "$root/ui/dist/index.html" ]; then
	rm -rf "$app/Contents/Resources/ui"
	cp -R "$root/ui/dist" "$app/Contents/Resources/ui"
else
	echo "note: ui/dist not built, so the app carries no UI from the bundle"
fi
sed -e "s/<string>__VERSION__<\/string>\(.*\)/<string>$version<\/string>\1/" "$here/Info.plist" > "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion $build_number" "$app/Contents/Info.plist"
if [ "$bundle_cli" = 1 ]; then
	[ -x "$root/bin/displacer" ] || { echo "bin/displacer not built (make build)" >&2; exit 1; }
	mkdir -p "$app/Contents/Helpers"
	cp "$root/bin/displacer" "$app/Contents/Helpers/displacer"
	"$here/sign.sh" "$app/Contents/Helpers/displacer"
fi
"$here/sign.sh" "$app"
echo "built $app"
