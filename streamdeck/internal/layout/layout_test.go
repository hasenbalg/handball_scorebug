package layout

import "testing"

func TestCoreAndXLCounts(t *testing.T) {
	if len(Buttons) != 30 {
		t.Fatalf("want 30 buttons, got %d", len(Buttons))
	}
	if BoundKeys(15) != 15 {
		t.Errorf("15-key deck must bind 15, got %d", BoundKeys(15))
	}
	if BoundKeys(32) != 30 {
		t.Errorf("XL must bind 30, got %d", BoundKeys(32))
	}
	for i, b := range Buttons {
		if b.Press == nil && b.Dynamic == nil {
			t.Errorf("button %d has no payload source", i)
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
		got := Buttons[i].Press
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

func TestXLExtrasUseCurrentScorebugActions(t *testing.T) {
	allowed := []string{"undo_timeout_home", "undo_timeout_away", "skip_break",
		"passive_clear", "log_delete_last", "hide_scorebug",
		"shootout_start", "shootout_home_goal", "shootout_home_miss",
		"shootout_away_goal", "shootout_away_miss", "shootout_undo_home",
		"shootout_undo_away", "shootout_stop", "reset"}
	for i := 15; i < len(Buttons); i++ {
		if !Buttons[i].XL {
			t.Errorf("button %d should be XL", i)
		}
		press := Buttons[i].Press
		if press == nil {
			press = Buttons[i].Dynamic(map[string]any{})
		}
		if len(press) != 1 {
			t.Fatalf("button %d payload shape", i)
		}
		found := false
		for _, a := range allowed {
			if _, ok := press[a]; ok {
				found = true
			}
		}
		if !found {
			t.Errorf("button %d has unexpected action %v", i, press)
		}
	}
}

func TestQuotaLabel(t *testing.T) {
	st := map[string]any{"home_timeouts": map[string]any{"total": 1.0, "max": 3.0}}
	v := KeyVisuals(st, 4)
	if v.Label != "Home\nTO 1/3" {
		t.Errorf("quota label = %q", v.Label)
	}
	if v.Dot != DotNone {
		t.Errorf("under quota should have no dot, got %v", v.Dot)
	}
}

func TestNoStateKeepsPlainLabel(t *testing.T) {
	v := KeyVisuals(map[string]any{}, 4)
	if v.Label != "Home\nTimeout" || v.Dot != DotNone {
		t.Errorf("no-state visuals = %+v", v)
	}
}

func TestOverQuotaRedDot(t *testing.T) {
	st := map[string]any{"away_timeouts": map[string]any{
		"total": 4.0, "max": 3.0, "over_total": true}}
	if v := KeyVisuals(st, 5); v.Dot != DotRed {
		t.Errorf("over_total should be red dot, got %v", v.Dot)
	}
	st2 := map[string]any{"home_timeouts": map[string]any{
		"total": 3.0, "max": 3.0, "over_half": true}}
	if v := KeyVisuals(st2, 4); v.Dot != DotRed {
		t.Errorf("over_half should be red dot, got %v", v.Dot)
	}
}

func TestWhistleAndPassiveDots(t *testing.T) {
	run := map[string]any{"running": true, "passive_team": "away"}
	if KeyVisuals(run, 7).Dot != DotWhite {
		t.Error("whistle key should dot while clock runs")
	}
	if KeyVisuals(run, 13).Dot != DotWhite {
		t.Error("passive-away key should dot when armed")
	}
	if KeyVisuals(run, 12).Dot != DotNone {
		t.Error("passive-home key must not dot when away is armed")
	}
	if KeyVisuals(run, 14).Dot != DotWhite {
		t.Error("pass -1 dots for any passive")
	}
	if KeyVisuals(map[string]any{}, 14).Dot != DotNone {
		t.Error("pass -1 must not dot without passive")
	}
}

func TestUndoGoalKeys(t *testing.T) {
	if v := Buttons[10].Press["home_score_change"]; v != -1 {
		t.Errorf("key 10 must undo home goal, got %v", v)
	}
	if v := Buttons[11].Press["away_score_change"]; v != -1 {
		t.Errorf("key 11 must undo away goal, got %v", v)
	}
}

func TestBreakDotOnSkipKey(t *testing.T) {
	if v := KeyVisuals(map[string]any{"break_active": true}, 17); v.Dot != DotWhite {
		t.Errorf("break_active should light the skip key, got %v", v.Dot)
	}
}

func TestHideToggleFollowsState(t *testing.T) {
	hidden := map[string]any{"hide_scorebug": true}
	if KeyVisuals(hidden, 20).Dot != DotWhite {
		t.Error("hide key should dot while hidden")
	}
	if p := Buttons[20].PressFor(hidden); p["hide_scorebug"] != false {
		t.Errorf("press while hidden must un-hide, got %v", p)
	}
	if p := Buttons[20].PressFor(map[string]any{}); p["hide_scorebug"] != true {
		t.Errorf("press while visible must hide, got %v", p)
	}
}

func TestResetNeedsDoublePress(t *testing.T) {
	var reset *Button
	for i := range Buttons {
		if _, ok := Buttons[i].Press["reset"]; ok {
			reset = &Buttons[i]
		} else if Buttons[i].Confirm > 0 {
			t.Errorf("only reset may require confirmation (button %d)", i)
		}
	}
	if reset == nil || reset.Confirm <= 0 {
		t.Fatal("reset button must exist with a confirm window")
	}
}

func TestShootoutDots(t *testing.T) {
	on := map[string]any{"shootout_active": true}
	if KeyVisuals(on, 21).Dot != DotWhite || KeyVisuals(on, 28).Dot != DotWhite {
		t.Error("7m start/stop should dot while shootout active")
	}
	if KeyVisuals(map[string]any{}, 21).Dot != DotNone {
		t.Error("7m start must not dot otherwise")
	}
}

func TestPassiveClearDot(t *testing.T) {
	if KeyVisuals(map[string]any{"passive_team": "home"}, 18).Dot != DotWhite {
		t.Error("passive clear should dot while passive is armed")
	}
}

func TestRunningDots(t *testing.T) {
	run := map[string]any{"running": true}
	if KeyVisuals(run, 2).Dot != DotNone || KeyVisuals(run, 3).Dot != DotWhite {
		t.Error("start/stop dots wrong while running")
	}
	if KeyVisuals(map[string]any{}, 2).Dot != DotWhite {
		t.Error("start key should dot when clock is stopped")
	}
}
