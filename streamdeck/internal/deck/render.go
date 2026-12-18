package deck

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"strconv"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// DotKind mirrors layout.DotKind without importing it (render takes a
// plain enum): 0 none, 1 white, 2 red.
type Dot int

const (
	DotNone Dot = iota
	DotWhite
	DotRed
)

// KeyImage renders one key face: centered multi-line label, optional
// colored border, optional status dot. The result is encoded in the
// device's native format and rotated 180° (the panels are mounted
// upside-down, KEY_FLIP=(true,true) in libstreamdeck).
func KeyImage(m Model, label string, border string, dot Dot) ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, m.W, m.H))
	draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)

	if border != "" {
		if c, ok := parseHexColor(border); ok {
			drawRoundedRect(img, 1, m.W-2, 1, m.H-2, 8, 3, c)
		}
	}

	lines := splitLines(label)
	size := float64(m.W) * 0.20
	if len(lines) > 2 {
		size *= 0.8
	}
	ttf, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(ttf, &opentype.FaceOptions{
		Size: size, DPI: 72, Hinting: font.HintingNone,
	})
	if err != nil {
		return nil, err
	}
	lineH := size * 1.15
	total := lineH * float64(len(lines))
	y := (float64(m.H)-total)/2 + size*0.85
	for _, ln := range lines {
		w := fixed2f(font.MeasureString(face, ln))
		x := (float64(m.W) - w) / 2
		d := &font.Drawer{Dst: img, Src: image.White, Face: face,
			Dot: fixed.P(int(x+0.5), int(y))}
		d.DrawString(ln)
		y += lineH
	}

	if dot != DotNone {
		c := color.NRGBA{255, 255, 255, 255}
		if dot == DotRed {
			c = color.NRGBA{255, 51, 51, 255}
		}
		drawDisc(img, m.W/2, int(float64(m.H)*0.85), m.W/12, c)
	}

	out := rotate180(img, m.W, m.H)
	if m.JPEG {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 90}); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	return encodeBMP(out, m.W, m.H)
}

func fixed2f(v fixed.Int26_6) float64 { return float64(v) / 64 }

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	return lines
}

func parseHexColor(s string) (color.NRGBA, bool) {
	var c color.NRGBA
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") {
		return c, false
	}
	hex := s[1:]
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 {
		return c, false
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return c, false
	}
	return color.NRGBA{byte(v >> 16), byte(v >> 8), byte(v), 255}, true
}

// drawRoundedRect strokes a rounded-rect outline of width w.
func drawRoundedRect(dst *image.NRGBA, x0, x1, y0, y1, r, w int, col color.NRGBA) {
	// straight edges
	for t := 0; t < w; t++ {
		for x := x0 + r; x <= x1-r; x++ {
			dst.Set(x, y0+t, col)
			dst.Set(x, y1-t, col)
		}
		for y := y0 + r; y <= y1-r; y++ {
			dst.Set(x0+t, y, col)
			dst.Set(x1-t, y, col)
		}
	}
	// corners: quarter-circle outlines
	for dy := 0; dy <= r; dy++ {
		for dx := 0; dx <= r; dx++ {
			d := float64((dy*dy + dx*dx))
			if d > float64(r*r) || d < float64((r-w)*(r-w)) {
				continue
			}
			dst.Set(x0+r-dx, y0+r-dy, col)
			dst.Set(x1-r+dx, y0+r-dy, col)
			dst.Set(x0+r-dx, y1-r+dy, col)
			dst.Set(x1-r+dx, y1-r+dy, col)
		}
	}
}

func drawDisc(dst *image.NRGBA, cx, cy, r int, c color.NRGBA) {
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			if (x-cx)*(x-cx)+(y-cy)*(y-cy) <= r*r {
				dst.Set(x, y, c)
			}
		}
	}
}

func rotate180(src *image.NRGBA, w, h int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			out.Set(w-1-x, h-1-y, src.At(x, y))
		}
	}
	return out
}

// encodeBMP writes an uncompressed 24-bit bottom-up BMP, the format
// the Original v1 expects.
func encodeBMP(img image.Image, w, h int) ([]byte, error) {
	rowSize := ((24*w + 31) / 32) * 4
	pix := rowSize * h
	var buf bytes.Buffer
	bw := binary.Write
	buf.WriteString("BM")
	bw(&buf, binary.LittleEndian, uint32(14+40+pix))
	bw(&buf, binary.LittleEndian, uint32(0))
	bw(&buf, binary.LittleEndian, uint32(14+40))
	bw(&buf, binary.LittleEndian, uint32(40))
	bw(&buf, binary.LittleEndian, int32(w))
	bw(&buf, binary.LittleEndian, int32(h))
	bw(&buf, binary.LittleEndian, uint16(1))
	bw(&buf, binary.LittleEndian, uint16(24))
	bw(&buf, binary.LittleEndian, uint32(0))
	bw(&buf, binary.LittleEndian, uint32(pix))
	bw(&buf, binary.LittleEndian, int32(2835))
	bw(&buf, binary.LittleEndian, int32(2835))
	bw(&buf, binary.LittleEndian, uint32(0))
	bw(&buf, binary.LittleEndian, uint32(0))
	row := make([]byte, rowSize)
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			row[x*3+0] = byte(b)
			row[x*3+1] = byte(g)
			row[x*3+2] = byte(r)
		}
		buf.Write(row)
	}
	return buf.Bytes(), nil
}
