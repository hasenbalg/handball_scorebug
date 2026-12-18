package status

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestUpdateStateFoldsLog(t *testing.T) {
	st := New("test")
	st.UpdateState(map[string]any{
		"home_team": "A", "away_team": "B",
		"home_score": 2.0, "away_score": 1.0,
		"time": "10:00", "period_name": "1st Half", "running": true,
		"log_version": 1.0,
		"match_log": []any{
			map[string]any{"clock": "09:58", "period": "1st Half",
				"type": "goal", "side": "home", "player": "7"},
		},
	})
	s := st.Snapshot()
	if s.HomeScore != 2 || s.Clock != "10:00" || !s.Running {
		t.Errorf("snapshot = %+v", s)
	}
	if len(s.MatchLog) != 1 || s.MatchLog[0].Player != "7" {
		t.Errorf("log = %+v", s.MatchLog)
	}
	// #63 contract: absent match_log keeps the previous log
	st.UpdateState(map[string]any{"home_score": 3.0})
	if s2 := st.Snapshot(); len(s2.MatchLog) != 1 || s2.HomeScore != 3 {
		t.Errorf("absent-key contract broken: %+v", s2)
	}
}

func TestStatusEndpoint(t *testing.T) {
	st := New("test")
	st.SetDeck("Stream Deck XL (Expanded 32-Key)", 32, 18)
	st.SetConnected(true)
	url, err := st.Start()
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	resp, err := http.Get(url + "/status")
	if err != nil {
		t.Fatal(err)
	}
	var s Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	if s.Deck == "" || !s.Connected || s.Version != "test" {
		t.Errorf("status = %+v", s)
	}
	resp, err = http.Get(url + "/")
	if err != nil {
		t.Fatal(err)
	}
	if resp.ContentLength == 0 {
		t.Error("empty window page")
	}
}
