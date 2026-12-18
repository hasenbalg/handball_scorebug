from flask import Flask, render_template, Response, request
from flask_socketio import SocketIO, emit
import discovery
from state import ScoreboardState, mutate, apply_update

import csv
import io
import logging
import os
import re
import time
from collections import Counter
logging.getLogger("geventwebsocket.handler").setLevel(logging.WARNING)
logging.basicConfig(level=logging.DEBUG)
log = logging.getLogger("timer")

app = Flask(__name__)
socketio = SocketIO(app, cors_allowed_origins="*")

# LAN discovery for the Stream Deck controller (see discovery.py);
# set SCOREBUG_DISCOVERY=0 to switch it off.
if os.environ.get("SCOREBUG_DISCOVERY", "1") != "0":
    discovery.start_discovery()


_last_broadcast_log_version = None


def broadcast_state(state=None):
    global _last_broadcast_log_version
    if state is None:
        state = ScoreboardState.load()

    public = state.to_public_dict()
    # #63: the match log (up to 1000 entries) is only re-sent when it
    # actually changed; the connect handler gives every new client the
    # full state, so an omitted key means "keep what you have".
    if public["log_version"] == _last_broadcast_log_version:
        public.pop("match_log", None)
    else:
        _last_broadcast_log_version = public["log_version"]
    socketio.emit("state_update", public)


@app.route("/")
def control():
    state = ScoreboardState.load()
    return render_template("control.html", game_state=state.to_public_dict())


@app.route("/display")
def display():
    state = ScoreboardState.load()
    return render_template("display.html", game_state=state.to_public_dict())


@app.route("/cube")
def cube():
    state = ScoreboardState.load()
    return render_template("cube.html", game_state=state.to_public_dict())


@socketio.on("update")
def handle_update(data):
    if not isinstance(data, dict):
        log.warning("update payload ignored (not a dict): %r", data)
        return

    def apply(state):
        apply_update(state, data)

    state = mutate(apply)
    broadcast_state(state)


def timer_thread():
    log.info("Timer thread started")
    while True:
        try:
            def tick(state):
                state.cleanup_suspensions()
                state.cleanup_cards()

            # update_time/update_timeouts run inside mutate()'s
            # WATCH/MULTI transaction, so a tick can never clobber a
            # concurrent handler mutation (lost update).
            state = mutate(tick)
            broadcast_state(state)
        except Exception as e:
            log.error("Timer thread error: %s", e)

        socketio.sleep(1)


@socketio.on("connect")
def start_background_tasks():
    if not getattr(start_background_tasks, "_started", False):
        socketio.start_background_task(timer_thread)
        start_background_tasks._started = True
    # Full state (incl. match log) to the new client: periodic
    # broadcasts may omit the log while unchanged (#63).
    emit("state_update", ScoreboardState.load().to_public_dict(), to=request.sid)


if __name__ == "__main__":
    # Local development entry point (production uses gunicorn, see Dockerfile)
    log.info("Starting development server on :5000")
    socketio.run(app, async_mode="gevent", debug=True,
                 use_reloader=False, host="0.0.0.0", port=5000)


# ----- Match report export (#12) -----

def _safe_filename(name: str) -> str:
    return re.sub(r"[^A-Za-z0-9._-]+", "_", name)[:60] or "match"


def _goals_per_player(scorers: list) -> dict:
    """{'7': 3, '11': 2, '': 1} — goals keyed by player number, '' = unrecorded."""
    counts = Counter(s if s is not None else "" for s in scorers)
    return {k: v for k, v in sorted(counts.items(), key=lambda kv: (-kv[1], kv[0]))}


def build_report(state: ScoreboardState) -> dict:
    return {
        "generated_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "home_team": state.home_team,
        "away_team": state.away_team,
        "final_score": {"home": state.home_score, "away": state.away_score},
        "period": state.period_name,
        "match_type": state.match_type,
        "half_minutes": state.half_minutes,
        "overtime_enabled": state.overtime_enabled,
        "shootout": {
            "home": state.home_shootout,
            "away": state.away_shootout,
            "confirmed_winner": state.shootout_confirmed_winner,
        },
        "timeouts": {
            "home": state.home_timeouts_taken,
            "away": state.away_timeouts_taken,
        },
        "goals_per_player": {
            "home": _goals_per_player(state.home_goal_scorers),
            "away": _goals_per_player(state.away_goal_scorers),
        },
        "match_log": state.match_log,
    }


@app.route("/export/report.json")
def export_json():
    import json as _json
    report = build_report(ScoreboardState.load())
    fname = _safe_filename(f"{report['home_team']}_vs_{report['away_team']}.json")
    return Response(
        _json.dumps(report, indent=2, ensure_ascii=False),
        mimetype="application/json",
        headers={"Content-Disposition": f'attachment; filename="{fname}"'},
    )


def report_csv(report: dict) -> str:
    buf = io.StringIO()
    w = csv.writer(buf)
    w.writerow(["Handball Match Report"])
    w.writerow(["Generated", report["generated_at"]])
    w.writerow([report["home_team"], report["final_score"]["home"],
                report["away_team"], report["final_score"]["away"]])
    w.writerow([])
    w.writerow(["Goals per player", "Home #", "Home goals", "Away #", "Away goals"])
    h = list(report["goals_per_player"]["home"].items())
    a = list(report["goals_per_player"]["away"].items())
    for i in range(max(len(h), len(a))):
        hp, hg = h[i] if i < len(h) else ("", "")
        ap, ag = a[i] if i < len(a) else ("", "")
        w.writerow(["", hp or "(unknown)", hg, ap or "(unknown)", ag])
    w.writerow([])
    w.writerow(["Timeline", "Period", "Type", "Side", "Player", "Detail"])
    for e in report["match_log"]:
        w.writerow([e["clock"], e["period"], e["type"], e["side"] or "",
                    e["player"] or "", e["detail"] or ""])
    return buf.getvalue()


@app.route("/export/report.csv")
def export_csv():
    report = build_report(ScoreboardState.load())
    fname = _safe_filename(f"{report['home_team']}_vs_{report['away_team']}.csv")
    return Response(
        report_csv(report), mimetype="text/csv",
        headers={"Content-Disposition": f'attachment; filename="{fname}"'},
    )