// Package sio is a minimal Socket.IO v5 / Engine.IO v4 client over a
// bare WebSocket — enough to receive "state_update" events and emit
// "update" events against the scorebug's flask-socketio server.
package sio

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Engine.IO packet types
const (
	ptOpen    = '0'
	ptClose   = '1'
	ptPing    = '2'
	ptPong    = '3'
	ptMessage = '4'
)

// Socket.IO packet types (second char of a message packet)
const (
	spConnect      = '0'
	spDisconnect   = '1'
	spEvent        = '2'
	spConnectError = '4'
)

// EncodeEvent builds a Socket.IO EVENT packet: 42["name", payload]
func EncodeEvent(name string, payload any) ([]byte, error) {
	arr := []any{name}
	if payload != nil {
		arr = append(arr, payload)
	}
	b, err := json.Marshal(arr)
	if err != nil {
		return nil, err
	}
	return append([]byte("42"), b...), nil
}

// DecodeEvent parses a Socket.IO EVENT packet ("42[...]") and returns
// the event name and the raw JSON of the first argument. ok=false for
// any non-EVENT frame.
func DecodeEvent(frame []byte) (name string, data json.RawMessage, ok bool) {
	if len(frame) < 4 || frame[0] != ptMessage || frame[1] != spEvent {
		return "", nil, false
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(frame[2:], &arr); err != nil || len(arr) == 0 {
		return "", nil, false
	}
	if err := json.Unmarshal(arr[0], &name); err != nil {
		return "", nil, false
	}
	if len(arr) > 1 {
		return name, arr[1], true
	}
	return name, nil, true
}

// Client is a single-connection Socket.IO client. After Dial returns
// nil error the connection is established and the namespace connected;
// the read loop runs in a goroutine and closes Done on any failure.
type Client struct {
	ws     *websocket.Conn
	mu     sync.Mutex
	on     func(name string, data json.RawMessage)
	Done   chan struct{}
	closed bool
}

// Dial connects to the scorebug at base ("http://host:port" or
// "host:port"). It performs the websocket-only Engine.IO handshake and
// the Socket.IO namespace connect before returning.
func Dial(base string, on func(name string, data json.RawMessage)) (*Client, error) {
	wsURL, err := wsURL(base)
	if err != nil {
		return nil, err
	}
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("websocket dial: %w", err)
	}
	c := &Client{ws: ws, on: on, Done: make(chan struct{})}

	// Engine.IO OPEN ("0{...}") must arrive first
	_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, msg, err := ws.ReadMessage()
	if err != nil || len(msg) == 0 || msg[0] != ptOpen {
		ws.Close()
		return nil, fmt.Errorf("expected Engine.IO open, got %q", msg)
	}
	// Socket.IO CONNECT to namespace "/". The scorebug's connect handler
	// emits an initial state_update that may arrive before or right
	// after the "40" ack, so buffer events until the ack is seen.
	if err := ws.WriteMessage(websocket.TextMessage, []byte("40")); err != nil {
		ws.Close()
		return nil, err
	}
	var early [][]byte
	for {
		_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, msg, err = ws.ReadMessage()
		if err != nil {
			ws.Close()
			return nil, fmt.Errorf("waiting for connect ack: %w", err)
		}
		if len(msg) >= 2 && msg[0] == ptMessage {
			switch msg[1] {
			case spConnect:
				if on != nil {
					for _, e := range early {
						if name, data, ok := DecodeEvent(e); ok {
							on(name, data)
						}
					}
				}
				go c.readLoop()
				return c, nil
			case spConnectError:
				ws.Close()
				return nil, fmt.Errorf("namespace connect error: %q", msg)
			case spEvent:
				early = append(early, msg)
				continue
			}
		}
	}
}

func wsURL(base string) (string, error) {
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	}
	u.Path = "/socket.io/"
	u.RawQuery = url.Values{"EIO": {"4"}, "transport": {"websocket"}}.Encode()
	return u.String(), nil
}

// Emit sends a Socket.IO event.
func (c *Client) Emit(name string, payload any) error {
	frame, err := EncodeEvent(name, payload)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return fmt.Errorf("connection closed")
	}
	_ = c.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return c.ws.WriteMessage(websocket.TextMessage, frame)
}

func (c *Client) Close() {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		c.ws.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
			time.Now().Add(time.Second))
		c.ws.Close()
	}
	c.mu.Unlock()
}

func (c *Client) readLoop() {
	defer close(c.Done)
	for {
		_ = c.ws.SetReadDeadline(time.Now().Add(60 * time.Second))
		_, msg, err := c.ws.ReadMessage()
		if err != nil {
			return
		}
		if len(msg) == 0 {
			continue
		}
		switch msg[0] {
		case ptPing: // Engine.IO v4: server pings, client pongs
			c.mu.Lock()
			_ = c.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			werr := c.ws.WriteMessage(websocket.TextMessage, []byte("3"))
			c.mu.Unlock()
			if werr != nil {
				return
			}
		case ptClose:
			return
		case ptMessage:
			if len(msg) >= 2 && msg[1] == spDisconnect {
				return
			}
			if name, data, ok := DecodeEvent(msg); ok && c.on != nil {
				c.on(name, data)
			}
		}
	}
}
