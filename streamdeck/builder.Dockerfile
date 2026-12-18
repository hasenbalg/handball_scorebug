# Builder for the Stream Deck controller binaries (#69).
# Produces fully self-contained executables:
#   linux/amd64   - static (musl), no runtime deps
#   windows/amd64 - static .exe, native HID (no driver install)
# darwin must be built on macOS (cgo cannot cross-compile to it):
#   see build.sh --darwin
FROM golang:1.22-alpine

RUN apk add --no-cache \
        musl-dev libusb-dev eudev-dev pkgconf git \
        mingw-w64-gcc mingw-w64-mingwrt \
        upx

WORKDIR /src
COPY go.mod ./
RUN go mod download || true
COPY . .
RUN go mod download

CMD ["/src/build.sh"]
