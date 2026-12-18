// Package status serves the controller's status window: which Stream
// Deck is connected, the scorebug connection state, a live score
// snapshot and the match log. It is a plain localhost HTTP server —
// no GUI dependency — opened in the system browser (app mode where
// available) so the binary stays fully static.
package status

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sync"
)

// LogEntry mirrors one match_log entry from the scorebug state.
type LogEntry struct {
	Clock  string `json:"clock"`
	Period string `json:"period"`
	Type   string `json:"type"`
	Side   string `json:"side"`
	Player string `json:"player"`
	Detail string `json:"detail"`
}

// Snapshot is the JSON contract of /status.
type Snapshot struct {
	Version     string     `json:"version"`
	Deck        string     `json:"deck"`         // "" = none found yet
	Keys        int        `json:"keys"`
	Bound       int        `json:"bound"`
	Server      string     `json:"server"`       // base URL in use
	Discovered  bool       `json:"discovered"`   // found via LAN discovery
	Connected   bool       `json:"connected"`    // socket live right now
	HomeTeam    string     `json:"home_team"`
	AwayTeam    string     `json:"away_team"`
	HomeScore   int        `json:"home_score"`
	AwayScore   int        `json:"away_score"`
	Clock       string     `json:"clock"`
	Period      string     `json:"period"`
	Running     bool       `json:"running"`
	MatchLog    []LogEntry `json:"match_log"`    // newest last, capped
	LogVersion  int        `json:"log_version"`
}

// Store is the thread-safe current status.
type Store struct {
	mu  sync.Mutex
	s   Snapshot
	srv *http.Server
}

// New returns a store pre-filled with static fields.
func New(version string) *Store {
	return &Store{s: Snapshot{Version: version, MatchLog: []LogEntry{}}}
}

func (st *Store) SetDeck(name string, keys, bound int) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.s.Deck, st.s.Keys, st.s.Bound = name, keys, bound
}

func (st *Store) SetServer(url string, discovered bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.s.Server, st.s.Discovered = url, discovered
}

func (st *Store) SetConnected(on bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.s.Connected = on
}

// UpdateState folds one state_update payload into the snapshot.
// Following the scorebug's bandwidth contract (#63), an absent
// match_log key means "keep what you have".
func (st *Store) UpdateState(state map[string]any) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s := &st.s
	s.HomeTeam, _ = state["home_team"].(string)
	s.AwayTeam, _ = state["away_team"].(string)
	s.HomeScore = num(state["home_score"])
	s.AwayScore = num(state["away_score"])
	s.Clock, _ = state["time"].(string)
	s.Period, _ = state["period_name"].(string)
	s.Running, _ = state["running"].(bool)
	if lv, ok := state["log_version"].(float64); ok {
		s.LogVersion = int(lv)
	}
	if raw, ok := state["match_log"].([]any); ok {
		log := make([]LogEntry, 0, len(raw))
		for _, e := range raw {
			m, ok := e.(map[string]any)
			if !ok {
				continue
			}
			log = append(log, LogEntry{
				Clock:  str(m["clock"]), Period: str(m["period"]),
				Type: str(m["type"]), Side: str(m["side"]),
				Player: str(m["player"]), Detail: str(m["detail"]),
			})
		}
		const keep = 200
		if len(log) > keep {
			log = log[len(log)-keep:]
		}
		s.MatchLog = log
	}
}

func str(v any) string { s, _ := v.(string); return s }
func num(v any) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return 0
}

// Snapshot returns a copy of the current status.
func (st *Store) Snapshot() Snapshot {
	st.mu.Lock()
	defer st.mu.Unlock()
	cp := st.s
	cp.MatchLog = append([]LogEntry(nil), st.s.MatchLog...)
	return cp
}

// Start serves the window on 127.0.0.1 with an ephemeral port and
// returns its URL.
func (st *Store) Start() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(st.Snapshot())
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page)
	})
	st.srv = &http.Server{Handler: mux}
	go st.srv.Serve(ln)
	return "http://" + ln.Addr().String(), nil
}

const page = `<!doctype html>
<html><head><meta charset="utf-8"><title>Scorebug Stream Deck</title>
<style>
 /* high contrast: pure black, white text, saturated accents, no dimming */
 body{background:#000;color:#fff;font-family:system-ui,sans-serif;margin:24px}
 h1{font-size:1.3rem} h2{font-size:.95rem;text-transform:uppercase;color:#ffd400;margin:1.4em 0 .4em}
 .card{background:#000;border:2px solid #fff;border-radius:10px;padding:14px 16px;margin:8px 0}
 .ok{color:#00ff88;font-weight:700} .bad{color:#ff4040;font-weight:700}
 td{padding:3px 12px 3px 0;font-size:.95rem;vertical-align:top}
 .clock{font-size:1.9rem;font-weight:700;font-variant-numeric:tabular-nums}
 .side-home{color:#55aaff;font-weight:700}.side-away{color:#ff6666;font-weight:700}
 .side-neutral{color:#ffaa00;font-weight:700}
 .dim{color:#e6e6e6;font-size:.85rem}
 #log div{border-bottom:1px solid #555;padding:4px 0}
 b{font-weight:700}
</style></head><body>
<h1>Scorebug Stream Deck <span id=ver class=dim></span></h1>
<div class=card>
 <h2 style="margin-top:0">Connection</h2>
 <div>Scorebug: <b id=srv></b> <span id=conn></span></div>
 <div>Stream Deck: <b id=deck>&mdash;</b> <span id=keys class=dim></span></div>
</div>
<div class=card>
 <span class=clock id=clock>--:--</span>
 <span id=period class=dim></span>
 <div><span class=side-home id=ht>Home</span>
      <b id=score>0 : 0</b>
      <span class=side-away id=at>Away</span></div>
</div>
<h2>Match Log</h2>
<div class=card id=log><span class=dim>waiting for state&hellip;</span></div>
<script>
async function tick(){
 try{
  const s = await (await fetch('/status')).json();
  ver.textContent = s.version;
  srv.textContent = s.server + (s.discovered ? ' (auto-discovered)' : '');
  conn.innerHTML = s.connected ? '<span class=ok>&#9679; connected</span>'
                               : '<span class=bad>&#9679; disconnected</span>';
  deck.textContent = s.deck || 'none found';
  keys.textContent = s.keys ? s.keys + ' keys, ' + s.bound + ' bound' : '';
  clock.textContent = s.clock || '--:--';
  period.textContent = (s.period||'') + (s.running ? ' \u00b7 running' : '');
  ht.textContent = s.home_team || 'Home'; at.textContent = s.away_team || 'Away';
  score.textContent = s.home_score + ' : ' + s.away_score;
  const log = document.getElementById('log');
  if (s.match_log && s.match_log.length){
   log.innerHTML = s.match_log.slice(-40).reverse().map(e =>
    '<div><span class=dim>' + e.clock + ' \u00b7 ' + e.period + '</span> ' +
    '<span class="side-' + (e.side||'neutral') + '">' + e.type +
    (e.player ? ' <b>' + e.player + '</b>' : '') +
    (e.detail ? ' \u2014 ' + e.detail : '') + '</span></div>').join('');
  }
 }catch(e){ conn.innerHTML = '<span class=bad>&#9679; window lost controller</span>'; }
}
tick(); setInterval(tick, 2000);
</script></body></html>`
