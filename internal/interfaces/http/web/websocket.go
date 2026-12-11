package web

import (
	"net/http"

	"github.com/gorilla/websocket"
)

// Conn is a WebSocket connection.
type Conn = websocket.Conn

// TextMessage is the type of a text frame.
const TextMessage = websocket.TextMessage

// PingMessage is the type of a ping control frame.
const PingMessage = websocket.PingMessage

// WebSocket upgrades the request and runs fn on the connection until it
// returns. fn reads the route parameters through c; the response is not
// buffered once the connection is taken over. Origins are not checked here:
// put the check in middleware before the route.
func WebSocket(fn func(c *Ctx, conn *Conn)) Handler {
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	return func(c *Ctx) error {
		if !c.IsWebSocketUpgrade() {
			return ErrUpgradeRequired
		}
		w, r := c.Raw()
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return nil // Upgrade has already answered
		}
		defer conn.Close()
		fn(c, conn)
		return nil
	}
}
