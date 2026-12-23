#!/bin/sh
# Builds Raw Photos Sync for Windows (x64) and Mac (Apple and Intel in one file) into release/.
# Needs Go 1.22 or later and Python 3; runs on any system.
set -e
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export CGO_ENABLED=0
go test ./...
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o "$work/win.exe" .
GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o "$work/arm64" .
GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o "$work/amd64" .
mkdir -p release
python3 - "$work" <<'P'
import struct, sys, zipfile
work = sys.argv[1]
read = lambda n: open(work + '/' + n, 'rb').read()

# a Mac universal file: a big-endian table, then each program on a 16 KB boundary
parts = [(0x01000007, 3, read('amd64')), (0x0100000C, 0, read('arm64'))]
head, body, at = struct.pack('>II', 0xCAFEBABE, len(parts)), b'', 1 << 14
for cpu, sub, d in parts:
    head += struct.pack('>IIIII', cpu, sub, at + len(body), len(d), 14)
    body += d + b'\0' * (-len(d) % (1 << 14))
universal = head.ljust(at, b'\0') + body

def pack(name, inside, data):
    z = zipfile.ZipFile('release/' + name, 'w', zipfile.ZIP_DEFLATED, compresslevel=9)
    i = zipfile.ZipInfo(inside, (2026, 1, 1, 0, 0, 0))
    i.create_system, i.external_attr, i.compress_type = 3, 0o100755 << 16, zipfile.ZIP_DEFLATED
    z.writestr(i, data)
    z.close()

pack('RawPhotosSync-Windows.zip', 'Raw Photos Sync.exe', read('win.exe'))
pack('RawPhotosSync-Mac.zip', 'Raw Photos Sync', universal)
P
ls -l release
