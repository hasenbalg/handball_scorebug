package discover

import "net"

// setBroadcast enables SO_BROADCAST on a UDP conn so datagrams may be
// sent to 255.255.255.255. Platform implementations live in
// broadcast_{unix,windows,other}.go; failure is non-fatal — the
// client still hears the server's periodic announcements.
func setBroadcast(conn *net.UDPConn) error {
	return setBroadcastPlatform(conn)
}
