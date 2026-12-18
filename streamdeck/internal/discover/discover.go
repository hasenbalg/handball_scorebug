// Package discover finds scorebug servers on the LAN. The server
// broadcasts a JSON announcement on udp/41234 every few seconds and
// answers the literal "PROBE" datagram unicast; we send a probe and
// also passively collect periodic announcements.
package discover

import (
	"encoding/json"
	"fmt"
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
		// Another process on this machine owns the port; we can still
		// hear nothing — report none rather than failing the run.
		return nil
	}
	defer conn.Close()

	_ = setBroadcast(conn)
	probe := []byte("PROBE")
	bcast := &net.UDPAddr{IP: net.IPv4bcast, Port: Port}
	deadline := time.Now().Add(timeout)
	_ = conn.SetReadDeadline(deadline)

	found := map[string]Server{}
	for {
		// Probe each round so a freshly started client does not have to
		// wait for the server's next periodic announcement.
		if time.Until(deadline) > 0 {
			_ = conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
			_, _ = conn.WriteToUDP(probe, bcast)
		}
		buf := make([]byte, 1024)
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				break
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
