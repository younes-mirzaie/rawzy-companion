# Rawzy for Windows and Mac

Copies the raw photos from [Rawzy on your phone](https://github.com/younes-mirzaie/homebrews-windows/tree/main/raw-photos)
to a folder on your computer over Wi-Fi. It never changes or deletes a file that is already there.

## Get it

1. Download `Rawzy-Windows.zip` (Windows 10 version 1809 or later) or `Rawzy-Mac.zip` (macOS 13 or later) from the
   [newest release](https://github.com/younes-mirzaie/rawzy-companion/releases/latest), unzip it and open the app.
   It isn't signed, so allow it the first time: **More info**, **Run anyway** on Windows, or **System Settings**,
   **Privacy & Security**, **Open Anyway** on a Mac.
2. In Rawzy on the phone, turn on **Web access** and scan the QR code on the computer.

## Build it

Run `windows/build.ps1` (.NET 10 SDK and Go) or `mac/build.sh` (Xcode's tools and Go).

## License

[MPL-2.0](LICENSE). Other people's work: [THIRD-PARTY.md](THIRD-PARTY.md).
