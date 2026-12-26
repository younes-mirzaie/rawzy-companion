#!/bin/bash
# This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
# If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.
#
# Puts the app from ../out/Rawzy-Mac.zip into ../out/Rawzy-Mac.dmg, with the window that asks to drag
# it to Applications. Needs Python 3.11. Installed copies update from the zip, so a release has both.
set -euo pipefail
cd "$(dirname "$0")"
out=${OUT:-../out}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
ditto -x -k "$out/Rawzy-Mac.zip" "$work"
python3 -m venv "$work/python"
"$work/python/bin/pip" install -q --only-binary :all: --require-hashes -r dmg-tools.txt
swift dmg.swift "$work"
rm -f "$out/Rawzy-Mac.dmg"
"$work/python/bin/dmgbuild" -s dmg.py -D work="$work" "Rawzy Companion" "$out/Rawzy-Mac.dmg"
hdiutil verify -quiet "$out/Rawzy-Mac.dmg"
ls -l "$out"
