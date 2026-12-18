package sio

import (
	"encoding/json"
	"testing"
)

func TestEncodeEvent(t *testing.T) {
	f, err := EncodeEvent("update", map[string]any{"home_score_change": 1})
	if err != nil {
		t.Fatal(err)
	}
	if string(f[:2]) != "42" {
		t.Fatalf("frame prefix = %q", f[:2])
	}
	var arr []any
	if err := json.Unmarshal(f[2:], &arr); err != nil {
		t.Fatal(err)
	}
	if arr[0] != "update" {
		t.Fatalf("event name = %v", arr[0])
	}
	m := arr[1].(map[string]any)
	if m["home_score_change"] != float64(1) {
		t.Fatalf("payload = %v", m)
	}
}

func TestDecodeEvent(t *testing.T) {
	name, data, ok := DecodeEvent([]byte(`42["state_update",{"running":true}]`))
	if !ok || name != "state_update" {
		t.Fatalf("decode failed: %q %v", name, ok)
	}
	var st map[string]any
	if err := json.Unmarshal(data, &st); err != nil || st["running"] != true {
		t.Fatalf("payload = %s", data)
	}
	// non-event frames must be rejected
	for _, bad := range []string{"2", "3", "40", "41", "44{}", "42", "42[]"} {
		if _, _, ok := DecodeEvent([]byte(bad)); ok {
			t.Errorf("should not decode: %s", bad)
		}
	}
}

func TestWsURL(t *testing.T) {
	u, err := wsURL("http://scorebug:80")
	if err != nil {
		t.Fatal(err)
	}
	if u != "ws://scorebug:80/socket.io/?EIO=4&transport=websocket" {
		t.Fatalf("url = %s", u)
	}
	u, _ = wsURL("https://ex.com:8443")
	if u != "wss://ex.com:8443/socket.io/?EIO=4&transport=websocket" {
		t.Fatalf("url = %s", u)
	}
}

// TestLiveServer runs only when SCOREBUG_URL points at a running
// scorebug (used by CI/docker smoke): verifies the whole Engine.IO v4
// handshake against the real flask-socketio server.
func TestLiveServer(t *testing.T) {
	base := liveURL()
	if base == "" {
		t.Skip("SCOREBUG_URL not set")
	}
	got := make(chan map[string]any, 8)
	c, err := Dial(base, func(name string, data json.RawMessage) {
		if name != "state_update" {
			return
		}
		var st map[string]any
		if json.Unmarshal(data, &st) == nil {
			got <- st
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// the connect handler's initial state_update must arrive
	select {
	case st := <-got:
		if _, ok := st["home_score"]; !ok {
			t.Fatal("initial state lacks home_score")
		}
	case <-timeout():
		t.Fatal("no initial state_update within 5s")
	}
	// emit must round-trip through the server and come back as state
	before := 0.0
	if err := c.Emit("update", map[string]any{"home_score_change": 1}); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case st := <-got:
			if hs, _ := st["home_score"].(float64); hs > before {
				return // score went up: full loop verified
			}
		case <-timeout():
			t.Fatal("emitted score change never came back")
		}
	}
}
