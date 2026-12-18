# handball_scorebug

A handball scoreboard (scorebug) for live video streams, designed for
chroma-keying: a transparent overlay on `/display`, operated from a
control panel on `/`.

<p>
  <img src="docs/screenshots/display.png" width="100%" alt="Scorebug overlay with teams, score, clock, suspensions and cards">
</p>
<p>
  <img src="docs/screenshots/control-panel.png" width="49%" alt="Control panel with all match sections">
  <img src="docs/screenshots/display-chroma-key.png" width="49%" alt="The same overlay keyed over a green screen">
</p>

The rules encoded here follow the official IHF *Rules of the Game* —
copies and a scorebug-relevant digest live in [`ref/`](ref/)
([`ref/RULES.md`](ref/RULES.md)). Core doctrine: the app **computes,
suggests, marks and warns, but the operator drives** — it never
whistles itself.

## Features

- **Broadcast overlay** (`/display`, transparent background) and a
  **cube variant** (`/cube`), both pushed live via WebSocket
- **Score + scorer numbers** — optional `#` per goal, `GOAL #23` flash
  on the overlay, goals-per-player in the export
- **Game clock** with drift-free updates, referee-whistle stop (2:8),
  auto-stop on suspension announcements
- **Match configuration** — match type, youth half lengths (2×30/2×25/
  2×20, 2:1), overtime on/off
- **Period logic** — overtime structure with the correct side-change
  rules (coin toss before each OT period, R10 Comment) and automatic
  break timers (10-minute half-time, 5 min before OT, 1 min between OT
  halves)
- **Suspensions** ticking on the game clock (2:8), automatic disqualification
  marking on a player's 3rd suspension (16:5), reduced-players-on-court display
- **Cards**, **team time-outs** with official quota flags (3 per match,
  2 per half, none in OT — 2:4 Comment, shown as dots on the overlay),
  **technical time-out** with countdown
- **Passive play** indicator with the 4-pass counter (7:4 +
  Clarification 4)
- **7-meter shootout** with alternating-order hints and
  operator-confirmed winner (2:2 Comment)
- **Match log** — every event (goals, 2-min, cards, time-outs, passive
  signal, period changes, breaks) kept chronologically and **exported
  as CSV or JSON** (`/export/report.csv`, `/export/report.json`) with
  goals-per-player and full timeline
- Redis-backed persistent state, survives restarts

## Keyboard shortcuts (control panel)

| Key | Action |
|---|---|
| `Space` | Start / pause game clock |
| `H` / `Shift+H` | Home + / − goal |
| `A` / `Shift+A` | Away + / − goal |
| `W` | Referee whistle |
| `P` | Next period |
| `C` | Side change |
| `S` | Save / push names & scores |

## Run

With Docker (scorebug + Redis + Caddy):

```bash
docker compose up --build
```

### Requirements

- Python 3.10+
- Redis Server
- pip

### Setup (Python virtual environment)

```bash
python3 -m venv env
source env/bin/activate   # Linux / macOS
# On Windows: venv\Scripts\activate

pip install --upgrade pip
pip install -r requirements.txt
```

### Installing Redis

```bash
# Debian/Ubuntu
sudo apt update && sudo apt install redis-server
sudo systemctl enable --now redis-server

# Redhat/Fedora
sudo dnf install redis && sudo systemctl enable --now redis

# macOS (Homebrew)
brew install redis && brew services start redis
```

### Run the app

```bash
redis-server   # if not already running
python app/app.py
```

| URL | Screen |
|---|---|
| `http://localhost:5000/` | control panel |
| `http://localhost:5000/display` | transparent scorebug overlay (chroma-key source) |
| `http://localhost:5000/cube` | 3-D cube variant |
| `http://localhost:5000/export/report.csv` / `.json` | match report export |

## Security model — trusted network only

There is **no authentication or authorization anywhere** in this app, by
design: it assumes a small, trusted arena LAN (scorebench, graphics PC,
referee's table). Be aware of exactly what that means:

- **Anyone who can reach the HTTP port can drive the match** — the
  Socket.IO `update` endpoint lets any client change scores, call
  time-outs, hand out suspensions or reset the game. There is no
  operator login and no shared secret.
- **`/export/report.csv|json` is unauthenticated** — match data is
  readable by anyone on the network.
- **CORS is open** (`cors_allowed_origins="*"`) so companion tools
  (e.g. the Stream Deck controller) can connect from any origin.
- **Redis holds the whole match state unencrypted** and by default
  listens without a password — keep it bound to localhost/the compose
  network, never expose 6379.
- The compose stack fronts the app with **Caddy (`:80` → scorebug:5000)**;
  it adds no access control, and plain HTTP means everything on the
  path can read and inject match traffic.

**Do not expose any of these ports to the internet or an untrusted
network.** If you must operate across sites, tunnel through a VPN
(WireGuard/Tailscale) or put an authenticating reverse proxy
(oauth2-proxy, authentik, Caddy `basic_auth`) in front of *all* routes
including `/export/*` and the Socket.IO endpoint.

Hardening items tracked in the issue queue: #60 (this documentation).

### Redis durability & backups

The entire live match lives in one Redis key. The compose stack runs
Redis with `maxmemory 64mb` + `noeviction` (under pressure it refuses
writes instead of silently evicting the scoreboard) and AOF
`appendfsync everysec`, so a crash loses at most one second of
scoring. Redis is only reachable on the compose network — never add a
`ports:` mapping for 6379.

For match archives, take a point-in-time snapshot after each period
or at full time:

```bash
tools/redis_backup.sh            # -> backups/scorebug-<timestamp>.rdb
```

The script keeps the 20 newest snapshots.

**Restore** (tested): with `appendonly yes` Redis loads the AOF and
**ignores `dump.rdb`**, so the snapshot must be loaded through a
one-off instance without AOF, which then rewrites the AOF from memory:

```bash
docker compose stop scorebug redis
rm -rf redis_data/appendonlydir
cp backups/scorebug-<timestamp>.rdb redis_data/dump.rdb
docker run --rm -v "$PWD/redis_data:/data" -p 127.0.0.1:6399:6379 \
    redis:7-alpine redis-server --appendonly no &
sleep 2
redis-cli -p 6399 config set appendonly yes   # rewrites AOF from loaded data
redis-cli -p 6399 shutdown nosave
docker compose up -d
```

## Stream Deck controller

The `streamdeck/` directory contains a native Go controller for Elgato
Stream Deck (Original / V2 / MK.2 and the Expanded 32-Key XL family):
physical buttons drive the scoreboard, the key LCDs paint live match
state, and a high-contrast status window shows the connected deck,
connection state and match log. The controller finds the scorebug
automatically — the server advertises itself on udp/41234 (published
in the compose file; disable with `SCOREBUG_DISCOVERY=0`). It replaced
the separate `handball_streamdeck` Python project (#69).

Self-contained binaries (all dependencies linked in) are built by the
`builder` container and served by the scorebug over the LAN:

```bash
docker compose --profile build run --rm builder   # → streamdeck/releases/
curl -O http://<scorebug-host>/download/streamdeck-linux-amd64
```

See [streamdeck/README.md](streamdeck/README.md) for wiring, udev
permissions and the key layout contract.

## Tests

```bash
cd tests && python3 -m unittest discover .   # scorebug
cd streamdeck && go test ./...               # Stream Deck controller
```

## Roadmap

See [ROADMAP.md](ROADMAP.md).
