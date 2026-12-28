// Package layout is the pure button model of the Stream Deck
// controller: payloads, labels and status dots derived from the
// scorebug state dict. No hardware, no rendering — fully testable.
//
// Two grids exist:
//
//	Buttons15 — the classic 15-key layout (muscle memory fixed)
//	Buttons32 — the XL grid from issue #81 (home left / away right,
//	            mirrored; clock under the timer keys; rows 3-4 double
//	            as the jersey-number pad after an event)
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
//	Label:   static text; LabelFn overrides it from live state
//	Color:   "home"/"away" pulls the border color from state
//	Quota:   "home"/"away" renders the live time-out quota in the label
//	Dot:     predicate over the scorebug state -> status dot
//	Hide:    render the key blank (e.g. time-outs exhausted, #81)
//	Dynamic: builds the press payload from the latest state (toggles)
//	Confirm: requires a second press within this window before the
//	         payload is emitted (destructive actions)
//	Pad:     "home"/"away" — pressing this key opens that team's
//	         jersey-number pad (#81); the number annotates the event
type Button struct {
	Label   string
	LabelFn func(state map[string]any) string
	Press   map[string]any
	Color   string
	Quota   string
	Dot     func(state map[string]any) DotKind
	Hide    func(state map[string]any) bool
	Dynamic func(state map[string]any) map[string]any
	Confirm time.Duration
	Pad     string
}

// PressFor returns the payload to emit, resolving toggles against the
// latest known state.
func (b Button) PressFor(state map[string]any) map[string]any {
	if b.Dynamic != nil {
		return b.Dynamic(state)
	}
	return b.Press
}

// Buttons15 is the classic 15-key layout. Keys 0-6 are muscle-memory
// fixed; the XL grid is deliberately different (#81).
var Buttons15 = []Button{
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
}

// timeoutAvailable reads the server's enforced quota flag (#81). A
// server without the field (older build) keeps the key visible.
func timeoutAvailable(s map[string]any, side string) bool {
	q, ok := s[side+"_timeouts"].(map[string]any)
	if !ok {
		return true
	}
	av, ok := q["available"].(bool)
	return !ok || av
}

func clockLabel(s map[string]any) string {
	if t, ok := s["time"].(string); ok && t != "" {
		return t
	}
	return "--:--"
}

func periodLabel(s map[string]any) string {
	if p, ok := s["period_name"].(string); ok && p != "" {
		return p
	}
	return "—"
}

// Buttons32 is the XL grid (4 rows x 8 columns): home half on the
// left, away half mirrored on the right, per the issue #81 sheet:
//
//	row 1: H Goal | TO-H | undo-H | Start | Stop | undo-A | TO-A | A Goal
//	row 2: H 7m | 7m-H miss | pass-H | CLOCK | PERIOD | pass-A | 7m-A miss | A 7m
//	row 3: utility block — doubles as number-pad cells 16-23
//	row 4: yellow-H | 2min-H | red-H | whistle | reset | red-A | 2min-A | yellow-A
//	       (doubles as number-pad cells 24-31)
//
// Card/suspension presses carry an empty dict so the server logs the
// event with player "??"; the number pad then annotates it (#81).
var Buttons32 = []Button{
	// row 1
	{Label: "Home\nGoal", Press: map[string]any{"home_score_change": 1}, Color: "home", Pad: "home"},
	{Label: "Timeout\nHome", Press: map[string]any{"timeout_home": true}, Color: "home", Quota: "home",
		Hide: func(s map[string]any) bool { return !timeoutAvailable(s, "home") }},
	{Label: "Home −1\nundo", Press: map[string]any{"home_score_change": -1}, Color: "home"},
	{Label: "Timer\nStart", Press: map[string]any{"start_timer": true},
		Dot: func(s map[string]any) DotKind { return dotBool(!truthy(s["running"])) }},
	{Label: "Timer\nStop", Press: map[string]any{"stop_timer": true},
		Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["running"])) }},
	{Label: "Away −1\nundo", Press: map[string]any{"away_score_change": -1}, Color: "away"},
	{Label: "Timeout\nAway", Press: map[string]any{"timeout_away": true}, Color: "away", Quota: "away",
		Hide: func(s map[string]any) bool { return !timeoutAvailable(s, "away") }},
	{Label: "Away\nGoal", Press: map[string]any{"away_score_change": 1}, Color: "away", Pad: "away"},
	// row 2
	{Label: "Home\n7m", Press: map[string]any{"home_7m": true}, Color: "home", Pad: "home"},
	{Label: "7m miss\nHome", Press: map[string]any{"home_7m_miss": true}, Color: "home", Pad: "home"},
	{Label: "Passive\nHome", Press: map[string]any{"passive_home": true}, Color: "home",
		Dot: func(s map[string]any) DotKind { return dotBool(s["passive_team"] == "home") }},
	{Label: "00:00", LabelFn: clockLabel},
	{Label: "—", LabelFn: periodLabel},
	{Label: "Passive\nAway", Press: map[string]any{"passive_away": true}, Color: "away",
		Dot: func(s map[string]any) DotKind { return dotBool(s["passive_team"] == "away") }},
	{Label: "7m miss\nAway", Press: map[string]any{"away_7m_miss": true}, Color: "away", Pad: "away"},
	{Label: "Away\n7m", Press: map[string]any{"away_7m": true}, Color: "away", Pad: "away"},
	// row 3 — utility block, number-pad territory
	{Label: "Home TO\nundo", Press: map[string]any{"undo_timeout_home": true}, Color: "home"},
	{Label: "Away TO\nundo", Press: map[string]any{"undo_timeout_away": true}, Color: "away"},
	{Label: "Skip\nBreak", Press: map[string]any{"skip_break": true},
		Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["break_active"])) }},
	{Label: "Log\nundo", Press: map[string]any{"log_delete_last": true}},
	{Label: "Passive\nclear", Press: map[string]any{"passive_clear": true},
		Dot: func(s map[string]any) DotKind { return dotBool(s["passive_team"] != nil) }},
	{Label: "Hide\nShow", Dynamic: func(s map[string]any) map[string]any {
		return map[string]any{"hide_scorebug": !truthy(s["hide_scorebug"])}
	}, Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["hide_scorebug"])) }},
	{Label: "7m\nStart", Press: map[string]any{"shootout_start": true},
		Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["shootout_active"])) }},
	{Label: "7m\nStop", Press: map[string]any{"shootout_stop": true},
		Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["shootout_active"])) }},
	// row 4 — penalties (mirrored), number-pad territory
	{Label: "Yellow\nHome", Press: map[string]any{"add_card_home": map[string]any{}}, Color: "home", Pad: "home"},
	{Label: "2 min\nHome", Press: map[string]any{"add_suspension_home": map[string]any{}}, Color: "home", Pad: "home"},
	{Label: "Red\nHome", Press: map[string]any{"add_card_home": map[string]any{"card": "red"}}, Color: "home", Pad: "home"},
	{Label: "Whistle\n(2:8)", Press: map[string]any{"referee_whistle": true},
		Dot: func(s map[string]any) DotKind { return dotBool(truthy(s["running"])) }},
	{Label: "Reset\n(2x)", Press: map[string]any{"reset": true}, Confirm: 2 * time.Second},
	{Label: "Red\nAway", Press: map[string]any{"add_card_away": map[string]any{"card": "red"}}, Color: "away", Pad: "away"},
	{Label: "2 min\nAway", Press: map[string]any{"add_suspension_away": map[string]any{}}, Color: "away", Pad: "away"},
	{Label: "Yellow\nAway", Press: map[string]any{"add_card_away": map[string]any{}}, Color: "away", Pad: "away"},
}

// LayoutFor returns the grid a deck with keyCount physical keys uses.
func LayoutFor(keyCount int) []Button {
	if keyCount > 15 {
		return Buttons32
	}
	return Buttons15
}

// BoundKeys reports how many layout entries a deck with keyCount
// physical keys gets.
func BoundKeys(keyCount int) int { return len(LayoutFor(keyCount)) }

// PadRange reports the number-pad cell range (inclusive) on XL grids:
// rows 3-4, sixteen cells for jersey numbers 1-16 (#81).
func PadRange(keyCount int) (lo, hi int, ok bool) {
	if keyCount <= 15 {
		return 0, 0, false
	}
	return 16, 31, true
}

// PadVisuals renders the jersey-number pad for one side: numbers
// 1-16 across the pad cells, bordered in the team's color.
func PadVisuals(state map[string]any, side string) []Visual {
	color, _ := state[side+"_color"].(string)
	out := make([]Visual, 0, 16)
	for n := 1; n <= 16; n++ {
		out = append(out, Visual{Label: itoa(n), Color: color, Dot: DotNone})
	}
	return out
}

// Visual is the render signature of one key: unchanged keys are not
// re-uploaded over USB.
type Visual struct {
	Label string
	Color string // hex like "#0af", "" = no border
	Dot   DotKind
}

// KeyVisuals derives the render signature for one button from the
// scorebug state (a decoded Socket.IO state_update payload).
func KeyVisuals(btn Button, state map[string]any) Visual {
	if btn.Hide != nil && btn.Hide(state) {
		return Visual{} // blank key: hidden per server policy (#81)
	}
	color := ""
	switch btn.Color {
	case "home":
		color, _ = state["home_color"].(string)
	case "away":
		color, _ = state["away_color"].(string)
	}
	label := btn.Label
	if btn.LabelFn != nil {
		label = btn.LabelFn(state)
	}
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
