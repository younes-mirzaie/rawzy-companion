# What's Rawzy Companion?

Raw made Easy. Copies the raw photos through [Rawzy on your phone](https://github.com/younes-mirzaie/homebrews-windows/tree/main/raw-photos)
to a folder on your computer over local network, encrypted.

## Downloads

1. Download `Rawzy-Windows.zip` (Windows 10 version 1809 or later) or `Rawzy-Mac.dmg` (macOS 13 or later) from the
   [newest release](https://github.com/younes-mirzaie/rawzy-companion/releases/latest). Unzip it on Windows, or drag
   Rawzy Companion to Applications on a Mac, then open the app.
   It isn't signed, so allow it the first time: **More info**, **Run anyway** on Windows, or **System Settings**,
   **Privacy & Security**, **Open Anyway** on a Mac.
2. In Rawzy on the phone, scan the QR code on the computer.

## Build it

Run `windows/build.ps1` (.NET 10 SDK and Go) or `mac/build.sh` (Xcode and Go). `mac/dmg.sh` makes the Mac disk image (Python 3.11).

## Privacy

Nothing goes to us. See the [privacy policy](PRIVACY.md).

## License

[MPL-2.0](LICENSE). Other people's work: [THIRD-PARTY.md](THIRD-PARTY.md).
