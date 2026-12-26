#!/bin/bash
# This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
# If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.
#
# Builds ../out/Rawzy-Mac.zip for Apple silicon and Intel. Needs Xcode and Go.
# VERSION, RELEASES and OUT are for testing updates: an older version that looks elsewhere for new ones.
set -euo pipefail
cd "$(dirname "$0")"
version=${VERSION:-$(cat ../VERSION)}
out=${OUT:-../out}
flags="-s -w -X main.version=$version"
[ -z "${RELEASES:-}" ] || flags+=" -X main.releasesURL=$RELEASES"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
app="$work/Rawzy Companion.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$out"

for arch in arm64 x86_64; do
  (cd ../core && CGO_ENABLED=0 GOOS=darwin GOARCH=${arch/x86_64/amd64} go build -trimpath -ldflags "$flags" -o "$work/core-$arch" .)
  swiftc -O -swift-version 5 -parse-as-library -target $arch-apple-macos13.0 -o "$work/app-$arch" App.swift Bell.swift Core.swift Direct.swift
done
lipo -create "$work"/core-* -output "$app/Contents/MacOS/sync-core"
lipo -create "$work"/app-* -output "$app/Contents/MacOS/Rawzy"
sed "s/>VERSION</>$version</" Info.plist > "$app/Contents/Info.plist"
cp icon.icns ../LICENSE ../THIRD-PARTY.md "$app/Contents/Resources/"
xcrun actool Assets.xcassets --compile "$app/Contents/Resources" --platform macosx --minimum-deployment-target 13.0 \
  --accent-color AccentColor --output-partial-info-plist "$work/assets.plist" > /dev/null
# no Apple developer account: signed without a name, which Apple silicon needs to run it at all.
# The hardened runtime keeps other programs from loading code into it.
codesign --force --options runtime --sign - "$app/Contents/MacOS/sync-core"
# macOS keeps what the person allowed, such as Bluetooth, for whatever meets this requirement. Without
# a name to go by, the usual one is only met by this very build, and each update would ask again.
id=$(/usr/libexec/PlistBuddy -c "Print CFBundleIdentifier" "$app/Contents/Info.plist")
codesign --force --options runtime --sign - --requirements "=designated => identifier \"$id\"" "$app"
codesign --display --requirements - "$app"
codesign --verify --deep --strict "$app"
ditto -c -k --norsrc --noextattr --keepParent "$app" "$out/Rawzy-Mac.zip"
ls -l "$out"
