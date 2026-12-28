// Command streamdeck is the Elgato Stream Deck controller for
// handball_scorebug: physical buttons drive the scoreboard and the
// keys paint live match state. It finds the scorebug automatically
// via LAN discovery (unless --host is given) and opens a status
// window showing the connected deck, connection state and match log.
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
	"sync"
	"syscall"
	"time"

	"github.com/hasenbalg/handball_scorebug/streamdeck/internal/deck"
	"github.com/hasenbalg/handball_scorebug/streamdeck/internal/discover"
	"github.com/hasenbalg/handball_scorebug/streamdeck/internal/layout"
	"github.com/hasenbalg/handball_scorebug/streamdeck/internal/sio"
	"github.com/hasenbalg/handball_scorebug/streamdeck/internal/status"
	"github.com/karalabe/hid"
)

// version is stamped by build.sh via -ldflags -X.
var version = "dev"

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
	host := flag.String("host", "", "scorebug host (empty = auto-discover on the LAN)")
	port := flag.String("port", "80", "scorebug port (only with --host)")
	disco := flag.Int("discover", 4, "seconds to listen for scorebug announcements")
	noWindow := flag.Bool("no-window", false, "do not open the status window")
	flag.Parse()
	log.SetFlags(log.Ltime)
	log.Printf("streamdeck %s", version)

	// --- status window (before HID so failures are visible too) ---
	store := status.New(version)
	windowURL, err := store.Start()
	if err != nil {
		log.Printf("status window: %v", err)
	} else {
		log.Printf("status window: %s", windowURL)
		if !*noWindow {
			if err := openWindow(windowURL); err != nil {
				log.Printf("could not open the status window (%v) — open %s in a browser", err, windowURL)
			}
		}
	}

	// --- Stream Deck ---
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
	btns := layout.LayoutFor(model.Keys)
	bound := len(btns)
	padLo, padHi, hasPad := layout.PadRange(model.Keys)
	store.SetDeck(model.Name, model.Keys, bound)
	log.Printf("connected to %s (%d keys)", model.Name, model.Keys)

	shown := map[int]layout.Visual{}
	stateCh := make(chan map[string]any, 1)
	emitCh := make(chan map[string]any, 16)
	var uiMu sync.Mutex  // shown + lastState
	var usbMu sync.Mutex // one USB image writer at a time
	lastState := map[string]any{}
	var padSide string
	var padDeadline time.Time

	paint := func(i int, v layout.Visual) bool {
		img, err := deck.KeyImage(model, v.Label, v.Color, deck.Dot(v.Dot))
		if err != nil {
			log.Printf("render key %d: %v", i, err)
			return false
		}
		usbMu.Lock()
		defer usbMu.Unlock()
		if err := deck.SetKeyImage(t, model, i, img); err != nil {
			log.Printf("upload key %d: %v", i, err)
			return false
		}
		return true
	}

	snapshot := func() map[string]any {
		uiMu.Lock()
		defer uiMu.Unlock()
		return lastState
	}

	refresh := func(state map[string]any) {
		uiMu.Lock()
		lastState = state
		padOn := padSide != ""
		uiMu.Unlock()
		for i := 0; i < bound; i++ {
			if hasPad && padOn && i >= padLo && i <= padHi {
				continue // the number pad owns these cells (#81)
			}
			v := layout.KeyVisuals(btns[i], state)
			uiMu.Lock()
			old, ok := shown[i]
			uiMu.Unlock()
			if ok && old == v {
				continue
			}
			if paint(i, v) {
				uiMu.Lock()
				shown[i] = v
				uiMu.Unlock()
			}
		}
	}

	// --- jersey-number pad (#81): an event key arms the pad for its
	// team; a number press annotates the event; the pad lapses after
	// 45 s or on the number press.
	paintPad := func(side string) {
		for i, v := range layout.PadVisuals(snapshot(), side) {
			k := padLo + i
			if paint(k, v) {
				uiMu.Lock()
				shown[k] = v
				uiMu.Unlock()
			}
		}
	}

	clearPad := func() {
		uiMu.Lock()
		padSide = ""
		uiMu.Unlock()
		refresh(snapshot())
	}

	armPad := func(side string) {
		if !hasPad {
			return
		}
		uiMu.Lock()
		padSide = side
		padDeadline = time.Now().Add(45 * time.Second)
		uiMu.Unlock()
		paintPad(side)
		go func() {
			time.Sleep(46 * time.Second)
			uiMu.Lock()
			expired := padSide != "" && !time.Now().Before(padDeadline)
			uiMu.Unlock()
			if expired {
				clearPad()
			}
		}()
	}

	// key polling -> emit channel. Confirm buttons need two presses
	// within their window; the first paints "Press Again?" and a
	// timer restores the normal face when the window lapses.
	go func() {
		last := make([]bool, model.Keys)
		confirmAt := make([]time.Time, model.Keys)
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
				if !pressed || k >= bound {
					continue
				}
				// an active number pad claims its cells first (#81)
				if hasPad {
					uiMu.Lock()
					side, active := padSide, padSide != "" && time.Now().Before(padDeadline)
					uiMu.Unlock()
					if active && k >= padLo && k <= padHi {
						emitCh <- map[string]any{"annotate_last": map[string]any{
							"side": side, "player": k - padLo + 1}}
						clearPad()
						continue
					}
				}
				btn := btns[k]
				if btn.Confirm > 0 {
					if time.Since(confirmAt[k]) <= btn.Confirm {
						confirmAt[k] = time.Time{}
						if p := btn.PressFor(snapshot()); p != nil {
							emitCh <- p
						}
						continue
					}
					confirmAt[k] = time.Now()
					again := layout.Visual{Label: "Press\nAgain?", Color: "#ff4040", Dot: layout.DotRed}
					if paint(k, again) {
						uiMu.Lock()
						shown[k] = again
						uiMu.Unlock()
					}
					idx, win := k, btn.Confirm
					go func() {
						time.Sleep(win)
						if time.Since(confirmAt[idx]) <= win {
							return // second press (or a new arm) owns the key now
						}
						v := layout.KeyVisuals(btns[idx], snapshot())
						if paint(idx, v) {
							uiMu.Lock()
							shown[idx] = v
							uiMu.Unlock()
						}
					}()
					continue
				}
				if p := btn.PressFor(snapshot()); p != nil {
					emitCh <- p
				}
				if btn.Pad != "" {
					armPad(btn.Pad)
				}
			}
		}
	}()

	// resolveServer returns the scorebug base URL: the explicit --host
	// wins, otherwise LAN discovery (re-run on every reconnect).
	explicit := *host != ""
	resolveServer := func() (string, bool) {
		if explicit {
			return fmt.Sprintf("http://%s:%s", *host, *port), false
		}
		servers := discover.Find(time.Duration(*disco) * time.Second)
		for _, s := range servers {
			log.Printf("discovered scorebug at %s", s.URL())
		}
		if len(servers) > 0 {
			return servers[0].URL(), true
		}
		log.Print("no scorebug discovered; falling back to localhost")
		return "http://localhost:80", false
	}

	// socket loop with retry + re-discovery
	go func() {
		for {
			base, discovered := resolveServer()
			store.SetServer(base, discovered)
			onEvent := func(name string, data json.RawMessage) {
				if name != "state_update" {
					return
				}
				var st map[string]any
				if err := json.Unmarshal(data, &st); err != nil {
					return
				}
				store.UpdateState(st)
				select {
				case stateCh <- st:
				default:
				}
			}
			client, err := sio.Dial(base, onEvent)
			if err != nil {
				log.Printf("connect to %s failed: %v (retry in 3s)", base, err)
				store.SetConnected(false)
				time.Sleep(3 * time.Second)
				continue
			}
			log.Printf("connected to scorebug at %s", base)
			store.SetConnected(true)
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
			store.SetConnected(false)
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
