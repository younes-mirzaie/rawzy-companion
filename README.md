# Raw Photos Sync

Copies the raw photos from the phone's Raw Photos app into the folder this program is in.

1. Download it: [Windows](https://github.com/younes-mirzaie/homebrews-windows/raw/main/raw-photos/sync/release/RawPhotosSync-Windows.zip)
   or [Mac](https://github.com/younes-mirzaie/homebrews-windows/raw/main/raw-photos/sync/release/RawPhotosSync-Mac.zip).
   Unzip it and move the program to the folder you want your photos in.
2. On the phone, open Raw Photos and turn on Web access.
3. Double-click the program. The first time, type the address and the code the phone shows. After
   that it only needs the double-click.

It adds the photos whose names aren't in the folder yet. It never replaces or deletes a file, so
edits saved into a DNG are safe. A photo you delete from the folder is copied again next time, unless
you delete it on the phone too.

The program isn't signed, so the first start needs an extra step:

- **Windows**: in "Windows protected your PC", choose More info, then Run anyway.
- **Mac**: after the warning, open System Settings, Privacy & Security, and choose Open Anyway.

The address and pairing are kept in your user settings folder (`Raw Photos Sync/settings.json`).
To use another phone, start it from a terminal with that phone's address.
