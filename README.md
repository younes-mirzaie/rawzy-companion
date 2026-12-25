# Rawzy for Windows and Mac

A small app for Windows and Mac that copies the raw photos from Rawzy on the phone into the
folder it is in, or one you choose. Rawzy for Windows 10 Mobile is in
[homebrews-windows](https://github.com/younes-mirzaie/homebrews-windows/tree/main/raw-photos).

1. Download it from [the newest release](https://github.com/younes-mirzaie/rawzy-companion/releases/latest):
   `Rawzy-Windows.zip` (Windows 10 version 1809 or later) or `Rawzy-Mac.zip`
   (macOS 13 or later). Unzip it and move the app to the folder you want your photos in, or install it (below).
2. On the phone, open Rawzy (0.4 or later) and turn on Web access.
3. Open the app. The first time it shows a QR code: tap Scan QR code on the phone and point the
   camera at it, or type the phone's code. After that, opening the app is enough, on any Wi-Fi the
   phone and the computer are both on.

You can also install it: put it in Applications on a Mac, or anywhere on Windows, and choose the
photo folder in the app. The folder is the same for every copy of the app on that computer.

You can link several phones, with Link another phone in Settings. The first one's photos go into the photo folder, and
each other phone gets a folder in it with its name. You can choose another folder for each phone in Settings; photos
that were already copied stay where they are. Two phones can't share a folder, because they can give different photos
the same name. A phone that is away doesn't hold up the others.

Settings (the gear) has the linked phones and their folders, automatic updates and background sync. Unlink there makes
the computer forget the phone. To remove the computer from the phone's list too, open Web access on
the phone and tap Unlink next to its name.

With Sync in the background on, here and in Rawzy on the phone (0.5 or later), new photos are copied
without opening either app, whenever the phone is awake or charging on the same Wi-Fi. The app then
starts when you sign in and stays in the notification area or the menu bar; closing its window doesn't
quit it.

If Rawzy on the phone (0.6 or later) is set to clear copied photos, the app proves each copy to the phone, also the
ones it made earlier. The phone deletes its own photo after the time you chose there. Copies you edited or
deleted here don't count, so those photos stay on the phone.

On a Mac, large copies from an iPhone nearby go over a direct Wi-Fi link when there is one, like AirDrop.

A copy that was cut off goes on where it stopped if the phone supports that and Rawzy stayed open on the computer.

It adds the photos whose names aren't in the folder yet. It never replaces or deletes a file, so
edits saved into a DNG are safe. A photo you delete from the folder is copied again next time, unless
you delete it on the phone too.

The app isn't signed, so the first start needs an extra step:

- **Windows**: in "Windows protected your PC", choose More info, then Run anyway.
- **Mac**: after the warning, open System Settings, Privacy & Security, and choose Open Anyway. Then
  allow it to find devices on your local network. macOS may ask that again after an update.

## What it does on the network

- **The phone**: it tries the phone's last address, then the local network, and sends its pairing only
  to a phone that proves it already knows it. If it can't find the phone (some guest and office
  networks keep devices apart), it asks for the address. In the background it tries the last address
  every 30 seconds until the phone answers, then every 5 minutes, and looks through the network again
  every half hour or when the computer joins another one.
- **Linking**: the QR code holds a new key and the computer's name. The phone keeps only a fingerprint
  of the key, and the computer finds the phone by asking for proof that it knows it.
- **GitHub**: each time it opens, it looks for a newer version in this project's releases, checks the
  download against the checksum GitHub lists, and replaces itself. Without internet it just syncs. In the
  background it looks once a day. With automatic updates off, it doesn't contact GitHub.

The address, pairing, photo folder and the other settings are kept in your user settings
folder (`Raw Photos Sync/settings.json`, after the app's first name).

## Building

`core/` is everything both systems share, in Go. `windows/` (WinUI 3) and `mac/` (SwiftUI) are its
windows. `art/` has the icon's drawings and `tools/render-art.js` makes the icon files from them. Build with
`windows/build.ps1` or `mac/build.sh`. The workflow runs the core's own checks and
builds both apps on every push, and on `main` a new number in `VERSION` becomes a release.

## License

[Mozilla Public License 2.0](LICENSE). Other people's work in the app is listed in [THIRD-PARTY.md](THIRD-PARTY.md).
