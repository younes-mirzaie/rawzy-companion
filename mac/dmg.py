# This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
# If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.
#
# What dmg.sh puts in the disk image, for dmgbuild. dmg.swift draws the background to fit.
work = defines["work"]
files = [work + "/Rawzy Companion.app"]
symlinks = {"Applications": "/Applications"}
icon = "icon.icns"
background = work + "/background.png"
window_rect = ((240, 240), (560, 360))
icon_locations = {"Rawzy Companion.app": (150, 210), "Applications": (410, 210)}
icon_size = 112
text_size = 13
# no hide_extensions: the mark it leaves on the app breaks the signature
