package deck

import (
	"bytes"
	"testing"
)

type fakeTransport struct {
	writes  [][]byte
	feature [][]byte
	in      []byte // returned by ReadReport
}

func (f *fakeTransport) WriteReport(b []byte) error {
	cp := append([]byte(nil), b...)
	f.writes = append(f.writes, cp)
	return nil
}
func (f *fakeTransport) ReadReport(b []byte) (int, error) {
	if f.in == nil {
		return 0, nil
	}
	n := copy(b, f.in)
	f.in = nil
	return n, nil
}
func (f *fakeTransport) WriteFeature(b []byte) error {
	f.feature = append(f.feature, append([]byte(nil), b...))
	return nil
}
func (f *fakeTransport) Close() error { return nil }

var xl = PIDs[0x006C]
var mk2 = PIDs[0x0080]
var orig = PIDs[0x0060]

func TestV2ImageFraming(t *testing.T) {
	f := &fakeTransport{}
	img := bytes.Repeat([]byte{0xAB}, 2500) // > 2 pages of 1016
	if err := SetKeyImage(f, xl, 7, img); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 3 {
		t.Fatalf("want 3 pages, got %d", len(f.writes))
	}
	h := f.writes[0][:8]
	want := []byte{0x02, 0x07, 7, 0, 0xF8, 0x03, 0x00, 0x00}
	if !bytes.Equal(h, want) {
		t.Fatalf("page0 header = %v, want %v", h, want)
	}
	last := f.writes[2][:8]
	if last[3] != 1 {
		t.Errorf("final page must set final flag: %v", last)
	}
	if len(f.writes[0]) != 1024 {
		t.Errorf("report must be padded to 1024, got %d", len(f.writes[0]))
	}
	// payload reassembly
	var got []byte
	for _, w := range f.writes {
		n := int(w[4]) | int(w[5])<<8
		got = append(got, w[8:8+n]...)
	}
	if !bytes.Equal(got, img) {
		t.Error("image bytes corrupted in framing")
	}
}

func TestV1ImageFraming(t *testing.T) {
	f := &fakeTransport{}
	img := bytes.Repeat([]byte{0x42}, 1000)
	if err := SetKeyImage(f, orig, 0, img); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 2 {
		t.Fatalf("want 2 pages (chunk=500), got %d", len(f.writes))
	}
	w := f.writes[0]
	if len(w) != 8191 {
		t.Fatalf("v1 report length = %d", len(w))
	}
	// logical key 0 remaps to physical 4 on the Original (mirrored cols)
	if w[0] != 0x02 || w[1] != 0x01 || w[2] != 1 || w[4] != 0 || w[5] != 5 {
		t.Errorf("v1 header wrong: %v", w[:6])
	}
	if f.writes[1][4] != 1 {
		t.Error("v1 final page flag missing")
	}
}

func TestV1KeyRemap(t *testing.T) {
	// logical 1 (row 0, col 1) must read physical col 3
	in := make([]byte, 16)
	in[1+3] = 1
	f := &fakeTransport{in: in}
	states, err := ReadKeys(f, orig)
	if err != nil {
		t.Fatal(err)
	}
	if !states[1] {
		t.Error("v1 remap failed: logical key 1 not set")
	}
}

func TestV2KeyRead(t *testing.T) {
	in := make([]byte, 4+32)
	in[4+9] = 2
	f := &fakeTransport{in: in}
	states, err := ReadKeys(f, xl)
	if err != nil {
		t.Fatal(err)
	}
	if !states[9] {
		t.Error("xl key 9 not read")
	}
}

func TestResetAndBrightness(t *testing.T) {
	f := &fakeTransport{}
	Reset(f, mk2)
	if f.feature[0][0] != 0x03 || f.feature[0][1] != 0x02 {
		t.Error("v2 reset feature wrong")
	}
	f = &fakeTransport{}
	Reset(f, orig)
	if f.feature[0][0] != 0x0B || f.feature[0][1] != 0x63 {
		t.Error("v1 reset feature wrong")
	}
	f = &fakeTransport{}
	SetBrightness(f, orig, 50)
	if f.feature[0][5] != 50 {
		t.Error("v1 brightness payload wrong")
	}
}

func TestKeyImageEncodings(t *testing.T) {
	jpg, err := KeyImage(xl, "Home +1", "#0af", DotRed)
	if err != nil {
		t.Fatal(err)
	}
	if jpg[0] != 0xFF || jpg[1] != 0xD8 {
		t.Error("XL image must be JPEG")
	}
	bmp, err := KeyImage(orig, "Home\nTimeout", "", DotWhite)
	if err != nil {
		t.Fatal(err)
	}
	if string(bmp[:2]) != "BM" {
		t.Error("Original image must be BMP")
	}
	if len(bmp) != 14+40+((24*72+31)/32)*4*72 {
		t.Errorf("BMP size = %d", len(bmp))
	}
}
