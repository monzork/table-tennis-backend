package handler_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"table-tennis-backend/internal/interfaces/http/handler"
	"table-tennis-backend/internal/interfaces/http/web"
)

func startBracketServer(t *testing.T) string {
	t.Helper()
	app := web.New()
	app.Get("/ws/brackets/:tournamentId", web.WebSocket(handler.WsBracketHandler))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go app.Listener(ln)
	t.Cleanup(func() { app.Shutdown(context.Background()) })
	return "ws://" + ln.Addr().String() + "/ws/brackets/"
}

// A quiet viewer is pinged, and answering keeps it registered past the pong wait.
func TestWsBracketHandler_PingsAndKeepsAnsweringViewers(t *testing.T) {
	restore := handler.SetWsKeepalive(50*time.Millisecond, 400*time.Millisecond)
	base := startBracketServer(t)

	conn, _, err := websocket.DefaultDialer.Dial(base+"keepalive-ok", nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	pings := make(chan struct{}, 64)
	conn.SetPingHandler(func(string) error {
		pings <- struct{}{}
		return conn.WriteControl(websocket.PongMessage, nil, time.Now().Add(time.Second))
	})
	go func() { // the client only answers pings while it is reading
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	waitForViewers(t, "keepalive-ok", 1)

	select {
	case <-pings:
	case <-time.After(2 * time.Second):
		t.Fatal("no ping within 2s")
	}
	time.Sleep(900 * time.Millisecond) // more than two pong waits
	if n := handler.GlobalBracketHub.Viewers("keepalive-ok"); n != 1 {
		t.Fatalf("answering viewer was dropped: %d viewers", n)
	}

	conn.Close()
	waitForViewers(t, "keepalive-ok", 0)
	restore()
}

// A viewer that never answers is dropped once the pong wait has passed.
func TestWsBracketHandler_DropsSilentViewers(t *testing.T) {
	restore := handler.SetWsKeepalive(50*time.Millisecond, 300*time.Millisecond)
	base := startBracketServer(t)

	conn, _, err := websocket.DefaultDialer.Dial(base+"keepalive-dead", nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close() // never reads, so never answers a ping
	waitForViewers(t, "keepalive-dead", 1)
	waitForViewers(t, "keepalive-dead", 0)
	restore()
}
