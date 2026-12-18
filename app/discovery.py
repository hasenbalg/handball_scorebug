"""LAN service discovery: the scorebug advertises itself on the
network so the Stream Deck controller can find it without being told
an address.

Protocol (UDP/41234, stdlib only):
  - every few seconds a JSON announcement is broadcast to 255.255.255.255:41234
  - a client may also send the literal "PROBE" (broadcast or unicast);
    the announcement is answered back to the sender
  - the announcement carries the USER-FACING port (the Caddy front-end,
    default 80), not the internal Flask port

Why UDP broadcast instead of mDNS/DNS-SD: the stack runs on a Docker
bridge network, where multicast never leaves the host — a plain
broadcast + published UDP port works with the existing compose setup.
"""

import json
import logging
import os
import socket
import threading
import time

log = logging.getLogger("discovery")

MAGIC = "handball-scorebug"
DISCOVERY_PORT = int(os.environ.get("SCOREBUG_DISCOVERY_PORT", "41234"))
ADVERTISE_PORT = int(os.environ.get("SCOREBUG_ADVERTISE_PORT", "80"))
ANNOUNCE_INTERVAL = 3.0


def announcement(advertise_port=None):
    return json.dumps({"magic": MAGIC, "port": advertise_port or ADVERTISE_PORT}).encode()


def parse_announcement(data):
    """Return the advertised port, or None if this is not ours."""
    try:
        obj = json.loads(data.decode("utf-8"))
    except (ValueError, UnicodeDecodeError):
        return None
    if not isinstance(obj, dict) or obj.get("magic") != MAGIC:
        return None
    port = obj.get("port")
    if not isinstance(port, int) or not (0 < port < 65536):
        return None
    return port


def start_discovery():
    """Bind the discovery socket and start the announcer thread.
    Returns the thread, or None when the socket could not be bound
    (e.g. another worker already owns it)."""
    try:
        sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_BROADCAST, 1)
        sock.bind(("0.0.0.0", DISCOVERY_PORT))
    except OSError as exc:
        log.warning("discovery disabled (cannot bind udp/%d: %s)", DISCOVERY_PORT, exc)
        return None
    sock.settimeout(1.0)
    thread = threading.Thread(target=_loop, args=(sock,), daemon=True, name="discovery")
    thread.start()
    log.info("advertising scorebug on udp/%d (user port %d)", DISCOVERY_PORT, ADVERTISE_PORT)
    return thread


def _loop(sock):
    last_announce = 0.0
    while True:
        try:
            if time.time() - last_announce >= ANNOUNCE_INTERVAL:
                try:
                    sock.sendto(announcement(), ("<broadcast>", DISCOVERY_PORT))
                except OSError:
                    pass
                last_announce = time.time()
            try:
                data, addr = sock.recvfrom(1024)
            except socket.timeout:
                continue
            if data.strip() == b"PROBE":
                try:
                    sock.sendto(announcement(), addr)
                except OSError:
                    pass
        except Exception:  # never let the announcer die silently
            log.exception("discovery loop error")
            time.sleep(1)
