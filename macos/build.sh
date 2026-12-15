#!/bin/sh
# Builds the macOS app into bin/Displacer.app with the Swift Package Manager
# alone (no Xcode project). It's signed ad hoc, or with SIGN_IDENTITY's
# Developer ID when that's set (see macos/sign.sh).
#
#   macos/build.sh [--bundle-cli] [version]
#
# --bundle-cli copies bin/displacer, or $DISPLACER_CLI when that's set,
# into the app (Contents/Helpers), so the app carries its own daemon.
# Without it the app uses the displacer next to it (bin/displacer), then
# ~/.local/bin, then PATH. UNIVERSAL=1 builds for Apple silicon and Intel
# both, as a release does; otherwise it's this Mac's architecture alone.
set -eu

bundle_cli=0
if [ "${1:-}" = "--bundle-cli" ]; then bundle_cli=1; shift; fi
version="${1:-$(cd "$(dirname "$0")/.." && scripts/version.sh)}"
case "$version" in v*) version="${version#v}" ;; esac
# The app shows and compares plain X.Y.Z: a dev build of 0.4.1-dev.3+gabc1234
# shows 0.4.1. The full version goes in DisplacerVersion, which the app
# hands the daemon, so a dev build is never offered an update.
short=$(printf '%s' "$version" | grep -oE '^[0-9]+\.[0-9]+\.[0-9]+' || echo 0.0.0)

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/.." && pwd)
app="$root/bin/Displacer.app"

arch=""
if [ "${UNIVERSAL:-}" = 1 ]; then arch="--arch arm64 --arch x86_64"; fi
# shellcheck disable=SC2086 # arch is two flags or none
swift build --package-path "$here" -c release $arch
# shellcheck disable=SC2086
bin_path="$(swift build --package-path "$here" -c release $arch --show-bin-path)"
exe="$bin_path/Displacer"

rm -rf "$app"
mkdir -p "$app/Contents/MacOS"
cp "$exe" "$app/Contents/MacOS/Displacer"
mkdir -p "$app/Contents/Resources"
cp "$here/AppIcon.icns" "$app/Contents/Resources/AppIcon.icns"
# SwiftPM's resource bundle (the poster face and its licence), where
# Poster.swift looks for it in an app.
cp -R "$bin_path/Displacer_Displacer.bundle" "$app/Contents/Resources/"
# The notices of what the app carries besides its own code (Sparkle's MIT).
rm -rf "$app/Contents/Resources/Licenses"
cp -R "$here/Licenses" "$app/Contents/Resources/Licenses"
# The window's UI (the NewUI default), built by `npm -w ui run build`.
if [ -f "$root/ui/dist/index.html" ]; then
	rm -rf "$app/Contents/Resources/ui"
	cp -R "$root/ui/dist" "$app/Contents/Resources/ui"
else
	echo "note: ui/dist not built, so the app carries no UI from the bundle"
fi
sed -e "s/<string>__VERSION__<\/string>\(.*\)/<string>$short<\/string>\1/" "$here/Info.plist" > "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Add :DisplacerVersion string $version" "$app/Contents/Info.plist"
# Sparkle, which installs updates (Updater.swift). The app isn't sandboxed,
# so it doesn't need Sparkle's XPC services. Its helpers are signed before
# the framework, and the framework before the app.
mkdir -p "$app/Contents/Frameworks"
cp -R "$bin_path/Sparkle.framework" "$app/Contents/Frameworks/"
sparkle="$app/Contents/Frameworks/Sparkle.framework"
rm -rf "$sparkle/Versions/B/XPCServices" "$sparkle/XPCServices"
"$here/sign.sh" "$sparkle/Versions/B/Autoupdate" "$sparkle/Versions/B/Updater.app" "$sparkle"
# Sparkle's public key, which only a release build carries: an app without
# it never installs an update (AppUpdater.canInstall).
if [ -n "${SPARKLE_PUBLIC_KEY:-}" ]; then
	/usr/libexec/PlistBuddy -c "Add :SUPublicEDKey string $SPARKLE_PUBLIC_KEY" "$app/Contents/Info.plist"
fi
if [ "$bundle_cli" = 1 ]; then
	cli="${DISPLACER_CLI:-$root/bin/displacer}"
	[ -x "$cli" ] || { echo "$cli not built (make build)" >&2; exit 1; }
	mkdir -p "$app/Contents/Helpers"
	cp "$cli" "$app/Contents/Helpers/displacer"
	"$here/sign.sh" "$app/Contents/Helpers/displacer"
fi
"$here/sign.sh" "$app"
echo "built $app"
