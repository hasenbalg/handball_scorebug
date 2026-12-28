# Stream Deck controller

A native Go controller for Elgato Stream Deck (Original, Original V2,
MK.2, XL) that drives the scorebug over Socket.IO and paints live
match state on the key LCDs. It replaces the former
`hasenbalg/handball_streamdeck` Python project (#69).

## Download a binary

Binaries are built by the `builder` container in the compose stack and
served by the scorebug itself over the LAN (see the security model in
the main README — no internet exposure):

```sh
# on the server, once per release:
docker compose --profile build run --rm builder
# → streamdeck/releases/streamdeck-linux-amd64
#   streamdeck/releases/streamdeck-windows-amd64.exe

# on any LAN machine:
curl -O http://<scorebug-host>/download/streamdeck-linux-amd64
```

Each binary is fully self-contained (statically linked, HID support
built in) — no runtime dependencies, nothing to install. macOS builds
must be produced on a Mac: `./build.sh --darwin`.

## Run

```sh
./streamdeck-linux-amd64            # that's it — see below
```

**Auto-discovery:** without `--host` the controller listens on
udp/41234 for the scorebug's announcements (the server broadcasts one
every 3 s and answers a `PROBE` immediately, so discovery takes a
second). The announcement carries the user-facing port; the source
address identifies the host. `--host <ip> --port <n>` pins the server
explicitly and skips discovery; `--discover <secs>` tunes the listen
window. On a Docker bridge network mDNS would never leave the host,
which is why this uses plain UDP broadcast + a published port.

**Status window:** on start the binary serves a high-contrast status
page on a random localhost port and opens it in a window: an app-mode
window (no browser chrome) from Edge/Chrome/msedge on Windows or any
Chromium-family browser on Linux, otherwise the default handler
(Firefox opens a tab). If nothing can be launched the URL is printed
with a hint and you can open it yourself. It shows which Stream Deck
is connected, the scorebug URL + live connection state, the current
score/clock and the match log, refreshing every 2 s. `--no-window`
suppresses the auto-open; the URL is always printed to the log.

Linux needs permission to open the HID device — either run as root or
install a udev rule:

```
SUBSYSTEM=="usb", ATTRS{idVendor}=="0fd9", MODE="0666"
```

The controller reconnects on its own if the scorebug restarts, and
re-paints keys only when their visual state actually changes.

## Key layout

Keys 1–15 (all decks):

```
┌────────┬────────┬────────┬────────┬────────┐
│ Home +1│ Away +1│  ▶     │  ■     │ Home   │
│  (red) │ (blue) │ Start  │  Stop  │ Timeout│
├────────┼────────┼────────┼────────┼────────┤
│ Side   │Whistle │Techni- │ Next   │ Home   │
│ Change │ (2:8)  │ Timeout│ Period │  −1    │
├────────┼────────┼────────┼────────┼────────┤
│ Away   │Passive │Passive │ Pass   │        │
│  −1    │ Home   │ Away   │  −1    │        │
└────────┴────────┴────────┴────────┴────────┘
```

Keys 16–18 (XL only): undo home TO, undo away TO, skip break.

Supported hardware: Stream Deck Original, Original V2, MK.2, and the
whole Expanded 32-Key XL family — Stream Deck XL (0x006C), Stream Deck
XL 2022 (0x008F) and the 32-key Stream Deck Module (0x00BA), which all
share one HID command set.

Live state on the keys:

- Team names from the scorebug on score/timeout keys; the +1 keys are
  tinted with the configured team colors.
- Timeout keys show the quota (`TO 1/3`) and get a red dot when the
  half/total quota is exceeded (the server refuses the goal-agnostic
  timeout then anyway — the dot tells you before you press).
- Start/Stop get a white dot on whichever action is currently valid.
- The skip-break key dots while a break timer runs.

## Layout contract

`internal/layout/layout.go` is the single source of truth for key
positions and Socket.IO payloads. Two grids exist:

**`Buttons15`** — the classic 15-key layout (keys 0–6 muscle-memory
fixed): `home/away_score_change` (±1), `start_timer`, `stop_timer`,
`timeout_home/away`, `side_change`, `referee_whistle`,
`technical_timeout`, `next_period`, `passive_home/away/pass`.

**`Buttons32`** — the XL grid from issue #81 (home left, away right,
mirrored):

```
row 1  Home Goal | TO Home | undo H | Timer Start | Timer Stop | undo A | TO Away | Away Goal
row 2  Home 7m   | 7m miss H | Passive H | CLOCK | PERIOD | Passive A | 7m miss A | Away 7m
row 3  TO undos, skip break, log undo, passive clear, hide/show, 7m start/stop
row 4  yellow/2min/red Home | whistle | Reset(2x) | red/2min/yellow Away
```

- **Clock**: the two keys under the timer keys show the live game
  clock and period name (repainted on every state update — one-second
  resolution).
- **Time-out policy (#81)**: the server enforces max 3 per match, 2
  per half, none in OT and one per team from match minute 55; the
  deck renders the TO key blank when `home/away_timeouts.available`
  is false.
- **Number pad**: pressing goal, 7m, 7m-miss, card or 2-min paints
  jersey numbers 1–16 (team color) over rows 3–4; pressing a number
  sends `annotate_last {side, player}` which attaches it to the
  event (goals also update the scorer list). The pad lapses after
  45 s or on the number press. 7m throws use `home/away_7m` (goal)
  and `home/away_7m_miss`; cards/suspensions press with player
  `??` and rely on the pad.
- **Reset** only fires on a double press within 2 s ("Press Again?").

When the scorebug protocol changes, update layout.go and the scorebug
together.

## Tests

```sh
go test ./...                        # unit tests (no hardware needed)
SCOREBUG_URL=http://localhost go test ./internal/sio/ -run TestLiveServer
                                     # live smoke vs a running stack
```

The USB protocol layer (`internal/deck`) is a byte-for-byte port of the
libstreamdeck 0.10.0 frame layouts (verified against its source), with
the Original v1 column remap covered by tests.
