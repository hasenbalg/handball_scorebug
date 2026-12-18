// Package discover finds scorebug servers on the LAN. The server
// broadcasts a JSON announcement on udp/41234 every few seconds and
// answers the literal "PROBE" datagram unicast; we send a probe and
// also passively collect periodic announcements.
package discover

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"sort"
	"time"
)

// Port is the shared discovery UDP port (must match app/discovery.py).
const Port = 41234

const magic = "handball-scorebug"

// Server is one discovered scorebug instance.
type Server struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

func (s Server) URL() string { return fmt.Sprintf("http://%s:%d", s.Host, s.Port) }

type announcement struct {
	Magic string `json:"magic"`
	Port  int    `json:"port"`
}

// ParseAnnouncement validates an announcement payload and returns the
// advertised user-facing port.
func ParseAnnouncement(data []byte) (int, bool) {
	var a announcement
	if err := json.Unmarshal(data, &a); err != nil || a.Magic != magic {
		return 0, false
	}
	if a.Port <= 0 || a.Port >= 65536 {
		return 0, false
	}
	return a.Port, true
}

// Find listens for `timeout` and returns every distinct server seen
// (probe answers and periodic announcements), sorted by address.
func Find(timeout time.Duration) []Server {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: Port})
	if err != nil {
		// Another process on this machine owns the port; we can hear
		// nothing. Log it — silent discovery failure is worse.
		log.Printf("discovery: cannot bind udp/%d (%v); is another controller running?", Port, err)
		return nil
	}
	defer conn.Close()

	_ = setBroadcast(conn)
	probe := []byte("PROBE")
	bcast := &net.UDPAddr{IP: net.IPv4bcast, Port: Port}
	deadline := time.Now().Add(timeout)

	sendProbe := func() {
		_ = conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
		_, _ = conn.WriteToUDP(probe, bcast)
	}
	sendProbe()

	found := map[string]Server{}
	buf := make([]byte, 1024)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		if remaining > time.Second {
			remaining = time.Second
		}
		_ = conn.SetReadDeadline(time.Now().Add(remaining))
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				// re-probe each second: the server's periodic
				// broadcast cannot cross the Docker bridge onto the
				// physical LAN, so the probe/answer path is what
				// makes discovery work across real networks
				if time.Until(deadline) > 0 {
					sendProbe()
				}
				continue
			}
			break
		}
		if port, ok := ParseAnnouncement(buf[:n]); ok {
			host := from.IP.String()
			found[host] = Server{Host: host, Port: port}
		}
	}
	out := make([]Server, 0, len(found))
	for _, s := range found {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}
