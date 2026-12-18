#!/bin/sh
# Cross-compile the Stream Deck controller into ./releases/.
# Inside the builder container this produces linux + windows builds.
# On macOS run:  ./build.sh --darwin   (needs Xcode CLT)
set -eu
cd "$(dirname "$0")"
out=releases
mkdir -p "$out"
version="${VERSION:-$(git -C .. describe --tags --always 2>/dev/null || date +%Y%m%d)}"
ldflags="-s -w -X main.version=$version"

if [ "${1:-}" = "--darwin" ]; then
    CGO_ENABLED=1 go build -ldflags "$ldflags" -o "$out/streamdeck-darwin-$(uname -m)" ./cmd/streamdeck
    echo "built $out/streamdeck-darwin-$(uname -m)"
    exit 0
fi

# linux/amd64 — fully static via musl + static libusb/eudev
CGO_ENABLED=1 GOOS=linux GOARCH=amd64 \
    go build -ldflags "$ldflags -extldflags '-static'" \
    -o "$out/streamdeck-linux-amd64" ./cmd/streamdeck

# windows/amd64 — native HID via mingw cross
CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=x86_64-w64-mingw32-gcc \
    go build -ldflags "$ldflags -extldflags '-static'" \
    -o "$out/streamdeck-windows-amd64.exe" ./cmd/streamdeck

upx --best "$out"/streamdeck-* 2>/dev/null || true
echo "version $version:"
ls -la "$out"
