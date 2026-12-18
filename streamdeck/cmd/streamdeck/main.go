// Command streamdeck is the Elgato Stream Deck controller for
// handball_scorebug: physical buttons drive the scoreboard and the
// keys paint live state (team colors, clock dots, time-out quota).
//
// Build: see streamdeck/build.sh (static binaries per OS).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hasenbalg/handball_scorebug/streamdeck/internal/deck"
	"github.com/hasenbalg/handball_scorebug/streamdeck/internal/layout"
	"github.com/hasenbalg/handball_scorebug/streamdeck/internal/sio"
	"github.com/karalabe/hid"
)

type hidTransport struct {
	dev hid.Device
}

func (h *hidTransport) WriteReport(b []byte) error { _, err := h.dev.Write(b); return err }

// ReadReport polls with a 50 ms timeout (libstreamdeck read_poll_hz).
func (h *hidTransport) ReadReport(b []byte) (int, error) {
	return h.dev.ReadTimeout(b, 50)
}

func (h *hidTransport) WriteFeature(b []byte) error {
	_, err := h.dev.SendFeatureReport(b)
	return err
}

func (h *hidTransport) Close() error { return h.dev.Close() }

func main() {
	host := flag.String("host", "localhost", "scorebug host")
	port := flag.String("port", "80", "scorebug port")
	flag.Parse()
	base := fmt.Sprintf("http://%s:%s", *host, *port)

	log.SetFlags(log.Ltime)
	if !hid.Supported() {
		log.Fatal("no HID support on this platform")
	}
	hids, err := hid.Enumerate(deck.VID, 0)
	if err != nil {
		log.Fatalf("HID enumerate: %v", err)
	}
	var found hid.Device
	var model deck.Model
	for _, di := range hids {
		if m, ok := deck.PIDs[di.ProductID]; ok {
			d, err := di.Open()
			if err != nil {
				log.Fatalf("found %s but could not open it: %v", di.Product, err)
			}
			found, model = d, m
			break
		}
	}
	if found == nil {
		log.Fatal("no supported Stream Deck found")
	}
	t := &hidTransport{dev: found}
	defer t.Close()
	if err := deck.ResetKeyStream(t, model); err != nil {
		log.Fatalf("deck init failed: %v", err)
	}
	if err := deck.Reset(t, model); err != nil {
		log.Printf("deck reset: %v", err)
	}
	deck.SetBrightness(t, model, 80)
	log.Printf("connected to %s (%d keys)", model.Name, model.Keys)

	bound := layout.BoundKeys(model.Keys)
	shown := map[int]layout.Visual{}
	stateCh := make(chan map[string]any, 1)
	emitCh := make(chan map[string]any, 16)

	refresh := func(state map[string]any) {
		for i := 0; i < bound; i++ {
			v := layout.KeyVisuals(state, i)
			if old, ok := shown[i]; ok && old == v {
				continue
			}
			img, err := deck.KeyImage(model, v.Label, v.Color, deck.Dot(v.Dot))
			if err != nil {
				log.Printf("render key %d: %v", i, err)
				continue
			}
			if err := deck.SetKeyImage(t, model, i, img); err != nil {
				log.Printf("upload key %d: %v", i, err)
				continue
			}
			shown[i] = v
		}
	}

	// key polling -> emit channel
	go func() {
		last := make([]bool, model.Keys)
		for {
			states, err := deck.ReadKeys(t, model)
			if err != nil {
				time.Sleep(100 * time.Millisecond)
				continue
			}
			if states == nil {
				continue
			}
			for k, pressed := range states {
				if pressed == last[k] {
					continue
				}
				last[k] = pressed
				if pressed && k < bound {
					if p := layout.Buttons[k].Press; p != nil {
						emitCh <- p
					}
				}
			}
		}
	}()

	// socket loop with retry
	go func() {
		for {
			onEvent := func(name string, data json.RawMessage) {
				if name != "state_update" {
					return
				}
				var st map[string]any
				if err := json.Unmarshal(data, &st); err != nil {
					return
				}
				select {
				case stateCh <- st:
				default:
				}
			}
			client, err := sio.Dial(base, onEvent)
			if err != nil {
				log.Printf("connect to %s failed: %v (retry in 3s)", base, err)
				time.Sleep(3 * time.Second)
				continue
			}
			log.Printf("connected to scorebug at %s", base)
			refresh(map[string]any{})
		live:
			for {
				select {
				case st := <-stateCh:
					refresh(st)
				case p := <-emitCh:
					if err := client.Emit("update", p); err != nil {
						log.Printf("emit failed: %v", err)
						break live
					}
				case <-client.Done:
					break live
				}
			}
			client.Close()
			log.Print("scorebug connection lost; reconnecting in 3s")
			time.Sleep(3 * time.Second)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	deck.Reset(t, model)
	log.Print("bye")
}
