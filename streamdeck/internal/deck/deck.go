// Package deck speaks the Elgato Stream Deck USB protocol. The frame
// layouts are ported byte-for-byte from the libstreamdeck Python
// library v0.10.0 (StreamDeckOriginal / OriginalV2 / XL classes).
package deck

import "fmt"

// VID is the Elgato USB vendor id.
const VID = 0x0FD9

// Model describes one Stream Deck hardware family and its protocol.
type Model struct {
	Name   string
	Keys   int
	Cols   int
	W, H   int  // native key image size in px
	JPEG   bool // false = 24-bit BMP (Original v1)
	V1     bool // true = Original v1 protocol (8191-byte reports)
	Report int  // total OUT report length incl. report-id byte
}

// PIDs maps a USB product id to its model. Only the grid-key visual
// decks the controller supports are listed.
var PIDs = map[uint16]Model{
	0x0060: {Name: "Stream Deck Original", Keys: 15, Cols: 5, W: 72, H: 72, JPEG: false, V1: true, Report: 8191},
	0x006D: {Name: "Stream Deck Original (V2)", Keys: 15, Cols: 5, W: 72, H: 72, JPEG: true, Report: 1024},
	0x0080: {Name: "Stream Deck MK2", Keys: 15, Cols: 5, W: 72, H: 72, JPEG: true, Report: 1024},
	0x00A5: {Name: "Stream Deck MK2 (scissor)", Keys: 15, Cols: 5, W: 72, H: 72, JPEG: true, Report: 1024},
	0x006C: {Name: "Stream Deck XL (Expanded 32-Key)", Keys: 32, Cols: 8, W: 96, H: 96, JPEG: true, Report: 1024},
	0x008F: {Name: "Stream Deck XL 2022 (Expanded 32-Key)", Keys: 32, Cols: 8, W: 96, H: 96, JPEG: true, Report: 1024},
	0x00B9: {Name: "Stream Deck MK2 module", Keys: 15, Cols: 5, W: 72, H: 72, JPEG: true, Report: 1024},
	0x00BA: {Name: "Stream Deck Module 32 (XL family)", Keys: 32, Cols: 8, W: 96, H: 96, JPEG: true, Report: 1024},
}

// Transport abstracts the HID device so the protocol is testable
// without hardware.
type Transport interface {
	WriteReport(b []byte) error           // OUT report, b[0] = report id
	ReadReport(b []byte) (int, error)     // IN report (may block/timeout)
	WriteFeature(b []byte) error          // SET_REPORT feature, b[0] = report id
	Close() error
}

// ConvertKeyV1 maps a logical key index to the physical index on the
// Original v1 (columns are mirrored within each row of 5).
func ConvertKeyV1(key, cols int) int {
	col := key % cols
	return (key - col) + ((cols - 1) - col)
}

// SetKeyImage streams an already-encoded key image (JPEG or BMP bytes
// in the device's native orientation) to one key.
func SetKeyImage(t Transport, m Model, key int, image []byte) error {
	if key < 0 || key >= m.Keys {
		return fmt.Errorf("invalid key index %d", key)
	}
	if m.V1 {
		return setKeyImageV1(t, m, key, image)
	}
	return setKeyImageV2(t, m, key, image)
}

func setKeyImageV1(t Transport, m Model, key int, image []byte) error {
	chunk := len(image) / 2
	key = ConvertKeyV1(key, m.Cols)
	page := 0
	for remaining := len(image); remaining > 0; {
		n := chunk
		if n > remaining {
			n = remaining
		}
		buf := make([]byte, m.Report)
		header := []byte{0x02, 0x01, byte(page + 1), 0, boolByte(n == remaining), byte(key + 1)}
		copy(buf, header)
		copy(buf[16:], image[page*chunk:page*chunk+n])
		if err := t.WriteReport(buf); err != nil {
			return err
		}
		remaining -= n
		page++
	}
	return nil
}

func setKeyImageV2(t Transport, m Model, key int, image []byte) error {
	const headerLen = 8
	chunk := m.Report - headerLen
	page := 0
	for remaining := len(image); remaining > 0; {
		n := chunk
		if n > remaining {
			n = remaining
		}
		buf := make([]byte, m.Report)
		buf[0] = 0x02
		buf[1] = 0x07
		buf[2] = byte(key)
		buf[3] = boolByte(n == remaining)
		buf[4] = byte(n & 0xFF)
		buf[5] = byte(n >> 8)
		buf[6] = byte(page & 0xFF)
		buf[7] = byte(page >> 8)
		copy(buf[headerLen:], image[page*chunk:page*chunk+n])
		if err := t.WriteReport(buf); err != nil {
			return err
		}
		remaining -= n
		page++
	}
	return nil
}

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// ResetKeyStream sends a blank image report so a previously interrupted
// partial write cannot corrupt subsequent images.
func ResetKeyStream(t Transport, m Model) error {
	buf := make([]byte, m.Report)
	buf[0] = 0x02
	return t.WriteReport(buf)
}

// Reset clears all key images (standby image).
func Reset(t Transport, m Model) error {
	if m.V1 {
		buf := make([]byte, 17)
		buf[0], buf[1] = 0x0B, 0x63
		return t.WriteFeature(buf)
	}
	buf := make([]byte, 32)
	buf[0], buf[1] = 0x03, 0x02
	return t.WriteFeature(buf)
}

// SetBrightness sets the global key brightness (0-100).
func SetBrightness(t Transport, m Model, percent int) error {
	if m.V1 {
		buf := make([]byte, 17)
		buf[0], buf[1], buf[2], buf[3], buf[4], buf[5] = 0x05, 0x55, 0xAA, 0xD1, 0x01, byte(percent)
		return t.WriteFeature(buf)
	}
	buf := make([]byte, 32)
	buf[0], buf[1], buf[2] = 0x03, 0x08, byte(percent)
	return t.WriteFeature(buf)
}

// ReadKeys polls the key-state IN report. Returns nil when no report
// was available (timeout).
func ReadKeys(t Transport, m Model) ([]bool, error) {
	if m.V1 {
		buf := make([]byte, 1+m.Keys)
		n, err := t.ReadReport(buf)
		if err != nil {
			return nil, err
		}
		if n < 1+m.Keys {
			return nil, nil
		}
		states := make([]bool, m.Keys)
		for k := 0; k < m.Keys; k++ {
			states[k] = buf[1+ConvertKeyV1(k, m.Cols)] != 0
		}
		return states, nil
	}
	buf := make([]byte, 4+m.Keys)
	n, err := t.ReadReport(buf)
	if err != nil {
		return nil, err
	}
	if n < 4+m.Keys {
		return nil, nil
	}
	states := make([]bool, m.Keys)
	for k := 0; k < m.Keys; k++ {
		states[k] = buf[4+k] != 0
	}
	return states, nil
}
