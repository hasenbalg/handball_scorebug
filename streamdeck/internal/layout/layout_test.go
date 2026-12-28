package layout

import "testing"

func TestLayoutCounts(t *testing.T) {
	if len(Buttons15) != 15 {
		t.Fatalf("want 15 buttons, got %d", len(Buttons15))
	}
	if len(Buttons32) != 32 {
		t.Fatalf("want 32 buttons, got %d", len(Buttons32))
	}
	if BoundKeys(15) != 15 {
		t.Errorf("15-key deck must bind 15, got %d", BoundKeys(15))
	}
	if BoundKeys(32) != 32 {
		t.Errorf("XL must bind 32, got %d", BoundKeys(32))
	}
	for i, b := range Buttons32 {
		if b.Press == nil && b.Dynamic == nil && b.LabelFn == nil {
			t.Errorf("XL button %d has no payload source and no display role", i)
		}
	}
}

func TestHistoricalPositionsUnchanged(t *testing.T) {
	want := []map[string]any{
		{"home_score_change": 1}, {"away_score_change": 1},
		{"start_timer": true}, {"stop_timer": true},
		{"timeout_home": true}, {"timeout_away": true},
		{"side_change": true},
	}
	for i, w := range want {
		got := Buttons15[i].Press
		if len(got) != len(w) {
			t.Fatalf("key %d payload mismatch: %v", i, got)
		}
		for k, v := range w {
			if got[k] != v {
				t.Fatalf("key %d payload mismatch: %v", i, got)
			}
		}
	}
}

// --- 15-key layout regressions -------------------------------------

func TestQuotaLabel(t *testing.T) {
	st := map[string]any{"home_timeouts": map[string]any{"total": 1.0, "max": 3.0}}
	v := KeyVisuals(Buttons15[4], st)
	if v.Label != "Home\nTO 1/3" {
		t.Errorf("quota label = %q", v.Label)
	}
	if v.Dot != DotNone {
		t.Errorf("under quota should have no dot, got %v", v.Dot)
	}
}

func TestNoStateKeepsPlainLabel(t *testing.T) {
	v := KeyVisuals(Buttons15[4], map[string]any{})
	if v.Label != "Home\nTimeout" || v.Dot != DotNone {
		t.Errorf("no-state visuals = %+v", v)
	}
}

func TestOverQuotaRedDot(t *testing.T) {
	st := map[string]any{"away_timeouts": map[string]any{
		"total": 4.0, "max": 3.0, "over_total": true, "available": false}}
	if v := KeyVisuals(Buttons15[5], st); v.Dot != DotRed {
		t.Errorf("over_total should be red dot, got %v", v.Dot)
	}
	st2 := map[string]any{"home_timeouts": map[string]any{
		"total": 3.0, "max": 3.0, "over_half": true, "available": false}}
	if v := KeyVisuals(Buttons15[4], st2); v.Dot != DotRed {
		t.Errorf("over_half should be red dot, got %v", v.Dot)
	}
}

func TestWhistleAndPassiveDots(t *testing.T) {
	run := map[string]any{"running": true, "passive_team": "away"}
	if KeyVisuals(Buttons15[7], run).Dot != DotWhite {
		t.Error("whistle key should dot while clock runs")
	}
	if KeyVisuals(Buttons15[13], run).Dot != DotWhite {
		t.Error("passive-away key should dot when armed")
	}
	if KeyVisuals(Buttons15[12], run).Dot != DotNone {
		t.Error("passive-home key must not dot when away is armed")
	}
	if KeyVisuals(Buttons15[14], run).Dot != DotWhite {
		t.Error("pass -1 dots for any passive")
	}
	if KeyVisuals(Buttons15[14], map[string]any{}).Dot != DotNone {
		t.Error("pass -1 must not dot without passive")
	}
}

func TestUndoGoalKeys(t *testing.T) {
	if v := Buttons15[10].Press["home_score_change"]; v != -1 {
		t.Errorf("key 10 must undo home goal, got %v", v)
	}
	if v := Buttons15[11].Press["away_score_change"]; v != -1 {
		t.Errorf("key 11 must undo away goal, got %v", v)
	}
}

func TestRunningDots(t *testing.T) {
	run := map[string]any{"running": true}
	if KeyVisuals(Buttons15[2], run).Dot != DotNone ||
		KeyVisuals(Buttons15[3], run).Dot != DotWhite {
		t.Error("start/stop dots wrong while running")
	}
	if KeyVisuals(Buttons15[2], map[string]any{}).Dot != DotWhite {
		t.Error("start key should dot when clock is stopped")
	}
}

// --- XL grid (#81) --------------------------------------------------

func TestXLGridMatchesIssue81Sheet(t *testing.T) {
	// row 1: goal/TO/undo flanking the timer keys
	checks := map[int]string{
		0:  "home_score_change",
		1:  "timeout_home",
		2:  "home_score_change",
		3:  "start_timer",
		4:  "stop_timer",
		5:  "away_score_change",
		6:  "timeout_away",
		7:  "away_score_change",
		8:  "home_7m",
		9:  "home_7m_miss",
		14: "away_7m_miss",
		15: "away_7m",
		24: "add_card_home",
		25: "add_suspension_home",
		26: "add_card_home",
		29: "add_card_away",
		30: "add_suspension_away",
		31: "add_card_away",
	}
	for i, action := range checks {
		if _, ok := Buttons32[i].Press[action]; !ok {
			t.Errorf("XL key %d must carry %v, has %v", i, action, Buttons32[i].Press)
		}
	}
	if Buttons32[0].Pad != "home" || Buttons32[7].Pad != "away" {
		t.Error("goal keys must arm their team's number pad")
	}
	if Buttons32[26].Press["add_card_home"].(map[string]any)["card"] != "red" {
		t.Error("key 26 must be the red home card")
	}
}

func TestXLTimeoutKeysHideWhenExhausted(t *testing.T) {
	avail := map[string]any{"home_timeouts": map[string]any{"available": true}}
	if v := KeyVisuals(Buttons32[1], avail); v.Label == "" {
		t.Error("available time-out key must not be blank")
	}
	gone := map[string]any{"home_timeouts": map[string]any{"available": false}}
	if v := KeyVisuals(Buttons32[1], gone); v != (Visual{}) {
		t.Errorf("exhausted time-out key must render blank, got %+v", v)
	}
	// older server without the flag: keep the key
	if v := KeyVisuals(Buttons32[1], map[string]any{}); v.Label == "" {
		t.Error("missing availability flag must keep the key visible")
	}
}

func TestXLClockAndPeriodKeys(t *testing.T) {
	st := map[string]any{"time": "42:17", "period_name": "2nd Half"}
	if v := KeyVisuals(Buttons32[11], st); v.Label != "42:17" {
		t.Errorf("clock key = %q", v.Label)
	}
	if v := KeyVisuals(Buttons32[12], st); v.Label != "2nd Half" {
		t.Errorf("period key = %q", v.Label)
	}
	if v := KeyVisuals(Buttons32[11], map[string]any{}); v.Label != "--:--" {
		t.Errorf("clock key without state = %q", v.Label)
	}
	if Buttons32[11].Press != nil || Buttons32[12].Press != nil {
		t.Error("display keys must not emit payloads")
	}
}

func TestXLNumberPadContract(t *testing.T) {
	lo, hi, ok := PadRange(32)
	if !ok || lo != 16 || hi != 31 {
		t.Fatalf("XL pad range = %d..%d (%v)", lo, hi, ok)
	}
	if _, _, ok := PadRange(15); ok {
		t.Error("15-key deck has no pad")
	}
	vis := PadVisuals(map[string]any{"home_color": "#0af"}, "home")
	if len(vis) != 16 || vis[0].Label != "1" || vis[15].Label != "16" {
		t.Errorf("pad visuals wrong: %d entries", len(vis))
	}
	if vis[0].Color != "#0af" {
		t.Errorf("pad must use the team color, got %q", vis[0].Color)
	}
}

func TestXLPenaltyPressesUseAnonymousPlaceholder(t *testing.T) {
	// empty dict => server logs player "??", the pad annotates after
	for _, i := range []int{24, 25, 30, 31} {
		for _, v := range Buttons32[i].Press {
			m, ok := v.(map[string]any)
			if !ok || len(m) != 0 {
				t.Errorf("key %d must press an empty dict payload, got %v", i, v)
			}
		}
	}
}

func TestHideToggleFollowsState(t *testing.T) {
	hidden := map[string]any{"hide_scorebug": true}
	if KeyVisuals(Buttons32[21], hidden).Dot != DotWhite {
		t.Error("hide key should dot while hidden")
	}
	if p := Buttons32[21].PressFor(hidden); p["hide_scorebug"] != false {
		t.Errorf("press while hidden must un-hide, got %v", p)
	}
	if p := Buttons32[21].PressFor(map[string]any{}); p["hide_scorebug"] != true {
		t.Errorf("press while visible must hide, got %v", p)
	}
}

func TestResetNeedsDoublePress(t *testing.T) {
	var reset *Button
	for i := range Buttons32 {
		if _, ok := Buttons32[i].Press["reset"]; ok {
			reset = &Buttons32[i]
		} else if Buttons32[i].Confirm > 0 {
			t.Errorf("only reset may require confirmation (button %d)", i)
		}
	}
	if reset == nil || reset.Confirm <= 0 {
		t.Fatal("reset button must exist with a confirm window")
	}
}

func TestShootoutDots(t *testing.T) {
	on := map[string]any{"shootout_active": true}
	if KeyVisuals(Buttons32[22], on).Dot != DotWhite ||
		KeyVisuals(Buttons32[23], on).Dot != DotWhite {
		t.Error("7m start/stop should dot while shootout active")
	}
	if KeyVisuals(Buttons32[22], map[string]any{}).Dot != DotNone {
		t.Error("7m start must not dot otherwise")
	}
}

func TestPassiveClearAndBreakDots(t *testing.T) {
	if KeyVisuals(Buttons32[20], map[string]any{"passive_team": "home"}).Dot != DotWhite {
		t.Error("passive clear should dot while passive is armed")
	}
	if v := KeyVisuals(Buttons32[18], map[string]any{"break_active": true}); v.Dot != DotWhite {
		t.Errorf("break_active should light the skip key, got %v", v.Dot)
	}
}
