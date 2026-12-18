// Package layout is the pure button model of the Stream Deck
// controller: payloads, labels and status dots derived from the
// scorebug state dict. No hardware, no rendering — fully testable.
package layout

import "time"

// DotKind is the status dot painted on a key.
type DotKind int

const (
	DotNone DotKind = iota
	DotWhite
	DotRed // over-quota warning
)

// Button describes one physical key.
//
//	Color:   "home"/"away" pulls the border color from state
//	Quota:   "home"/"away" renders the live time-out quota in the label
//	Dot:     predicate over the scorebug state -> status dot
//	XL:      only bound on decks with more than 15 keys
//	Dynamic: builds the press payload from the latest state (toggles)
//	Confirm: requires a second press within this window before the
//	         payload is emitted (destructive actions)
type Button struct {
	Label   string
	Press   map[string]any
	Color   string
	Quota   string
	Dot     func(state map[string]any) DotKind
	XL      bool
	Dynamic func(state map[string]any) map[string]any
	Confirm time.Duration
}

// PressFor returns the payload to emit, resolving toggles against the
// latest known state.
func (b Button) PressFor(state map[string]any) map[string]any {
	if b.Dynamic != nil {
		return b.Dynamic(state)
	}
	return b.Press
}

// Buttons is the deck layout. Keys 0-6 keep their historical
// positions (muscle memory); the XL block is contiguous at the end.
var Buttons = []Button{
	{Label: "Home +1", Press: map[string]any{"home_score_change": 1}, Color: "home"},
	{Label: "Away +1", Press: map[string]any{"away_score_change": 1}, Color: "away"},
	{Label: "Timer\nStart", Press: map[string]any{"start_timer": true},
		Dot: func(s map[string]any) DotKind { return dotBool(!truthy(s["running"])) }},
	{Label: "Timer\nStop", Press: map[string]any{"stop_timer": true},
		Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["running"])) }},
	{Label: "Home\nTimeout", Press: map[string]any{"timeout_home": true}, Color: "home", Quota: "home"},
	{Label: "Away\nTimeout", Press: map[string]any{"timeout_away": true}, Color: "away", Quota: "away"},
	{Label: "Side\nChange", Press: map[string]any{"side_change": true}},
	{Label: "Whistle\n(2:8)", Press: map[string]any{"referee_whistle": true},
		Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["running"])) }},
	{Label: "Technical\nTimeout", Press: map[string]any{"technical_timeout": true}},
	{Label: "Next\nPeriod", Press: map[string]any{"next_period": true}},
	{Label: "Home −1\nundo", Press: map[string]any{"home_score_change": -1}, Color: "home"},
	{Label: "Away −1\nundo", Press: map[string]any{"away_score_change": -1}, Color: "away"},
	{Label: "Passive\nHome", Press: map[string]any{"passive_home": true}, Color: "home",
		Dot: func(s map[string]any) DotKind { return dotBool(s["passive_team"] == "home") }},
	{Label: "Passive\nAway", Press: map[string]any{"passive_away": true}, Color: "away",
		Dot: func(s map[string]any) DotKind { return dotBool(s["passive_team"] == "away") }},
	{Label: "Pass\n−1", Press: map[string]any{"passive_pass": true},
		Dot: func(s map[string]any) DotKind { return dotBool(s["passive_team"] != nil) }},
	// --- extended keys, only bound on decks with >15 keys (XL/Pedestal)
	{Label: "Home TO\nundo", Press: map[string]any{"undo_timeout_home": true}, Color: "home", XL: true},
	{Label: "Away TO\nundo", Press: map[string]any{"undo_timeout_away": true}, Color: "away", XL: true},
	{Label: "Skip\nBreak", Press: map[string]any{"skip_break": true},
		Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["break_active"])) }, XL: true},
	{Label: "Passive\nclear", Press: map[string]any{"passive_clear": true},
		Dot: func(s map[string]any) DotKind { return dotBool(s["passive_team"] != nil) }, XL: true},
	{Label: "Log\nundo", Press: map[string]any{"log_delete_last": true}, XL: true},
	{Label: "Hide\nShow", XL: true,
		Dynamic: func(s map[string]any) map[string]any {
			return map[string]any{"hide_scorebug": !truthy(s["hide_scorebug"])}
		},
		Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["hide_scorebug"])) }},
	// --- 7m shootout block (only useful when a match goes to 7m)
	{Label: "7m\nStart", Press: map[string]any{"shootout_start": true}, XL: true,
		Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["shootout_active"])) }},
	{Label: "7m Home\nscore", Press: map[string]any{"shootout_home_goal": true}, Color: "home", XL: true},
	{Label: "7m Home\nmiss", Press: map[string]any{"shootout_home_miss": true}, Color: "home", XL: true},
	{Label: "7m Away\nscore", Press: map[string]any{"shootout_away_goal": true}, Color: "away", XL: true},
	{Label: "7m Away\nmiss", Press: map[string]any{"shootout_away_miss": true}, Color: "away", XL: true},
	{Label: "7m Home\nundo", Press: map[string]any{"shootout_undo_home": true}, Color: "home", XL: true},
	{Label: "7m Away\nundo", Press: map[string]any{"shootout_undo_away": true}, Color: "away", XL: true},
	{Label: "7m\nStop", Press: map[string]any{"shootout_stop": true}, XL: true,
		Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["shootout_active"])) }},
	// destructive: needs two presses within 2 s
	{Label: "Reset\n(2x)", Press: map[string]any{"reset": true}, XL: true, Confirm: 2 * time.Second},
}

func dotBool(b bool) DotKind {
	if b {
		return DotWhite
	}
	return DotNone
}

func truthy(v any) bool {
	b, _ := v.(bool)
	return b
}

// BoundKeys reports how many Buttons entries a deck with keyCount
// physical keys gets. The XL block is contiguous at the end.
func BoundKeys(keyCount int) int {
	n := 0
	for _, b := range Buttons {
		if b.XL && keyCount <= 15 {
			break
		}
		n++
	}
	return n
}

// Visual is the render signature of one key: unchanged keys are not
// re-uploaded over USB.
type Visual struct {
	Label string
	Color string // hex like "#0af", "" = no border
	Dot   DotKind
}

// KeyVisuals derives the render signature for one key from the
// scorebug state (a decoded Socket.IO state_update payload).
func KeyVisuals(state map[string]any, index int) Visual {
	btn := Buttons[index]
	color := ""
	switch btn.Color {
	case "home":
		color, _ = state["home_color"].(string)
	case "away":
		color, _ = state["away_color"].(string)
	}
	label := btn.Label
	dot := DotNone
	if btn.Dot != nil {
		dot = btn.Dot(state)
	}
	if btn.Quota != "" {
		if q, ok := state[btn.Quota+"_timeouts"].(map[string]any); ok && len(q) > 0 {
			total := num(q["total"])
			max := num(q["max"])
			if max == 0 {
				max = 3
			}
			label = firstLine(btn.Label) + "\nTO " + itoa(total) + "/" + itoa(max)
			if truthy(q["over_total"]) || truthy(q["over_half"]) {
				dot = DotRed
			}
		}
	}
	return Visual{Label: label, Color: color, Dot: dot}
}

func firstLine(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			return s[:i]
		}
	}
	return s
}

func num(v any) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return 0
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}
