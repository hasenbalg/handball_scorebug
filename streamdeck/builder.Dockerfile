# Builder for the Stream Deck controller binaries (#69).
# Produces fully self-contained executables:
#   linux/amd64   - static (musl), no runtime deps
#   windows/amd64 - static .exe, native HID (no driver install)
# darwin must be built on macOS (cgo cannot cross-compile to it):
#   see build.sh --darwin
FROM golang:1.22-alpine

RUN apk add --no-cache \
        gcc musl-dev linux-headers libusb-dev eudev-dev pkgconf git \
        mingw-w64-gcc \
        upx

WORKDIR /src
COPY go.mod ./
RUN go mod download || true
COPY . .
RUN go mod download && chmod +x /src/build.sh

CMD ["/src/build.sh"]
