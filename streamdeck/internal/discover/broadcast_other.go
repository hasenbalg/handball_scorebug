//go:build !unix && !windows

package discover

import "net"

func setBroadcastPlatform(*net.UDPConn) error { return nil }
