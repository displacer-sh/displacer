#!/bin/sh
# Regenerates macos/AppIcon.icns from the Crescent in Mark.swift. Run it after
# changing the mark; the .icns is committed so `make app` doesn't need it.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -r "$work"' EXIT
swiftc -o "$work/render" "$here/../Sources/Displacer/Mark.swift" "$here/main.swift"
mkdir "$work/AppIcon.iconset"
"$work/render" "$work/AppIcon.iconset"
iconutil -c icns -o "$here/../AppIcon.icns" "$work/AppIcon.iconset"
echo "wrote $here/../AppIcon.icns"
