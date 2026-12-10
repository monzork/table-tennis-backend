package handler_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"
	"time"

	"table-tennis-backend/internal/interfaces/http/handler"

	"github.com/gorilla/websocket"
)

func TestBracketHub_RegisterAndUnregister(t *testing.T) {
	if handler.GlobalBracketHub == nil {
		t.Fatal("GlobalBracketHub should be initialized")
	}

	dummyConn1 := &web.Conn{}
	dummyConn2 := &web.Conn{}
	tID := "tournament-123"

	handler.GlobalBracketHub.Register(tID, dummyConn1)
	handler.GlobalBracketHub.Register(tID, dummyConn2)
	handler.GlobalBracketHub.Unregister(tID, dummyConn1)
	handler.GlobalBracketHub.Unregister(tID, dummyConn2)
	handler.GlobalBracketHub.Unregister("non-existent", dummyConn1)
}

func TestBracketHub_BroadcastToEmpty(t *testing.T) {
	handler.GlobalBracketHub.Broadcast("non-existent-tID", map[string]string{"type": "reload"})
	handler.GlobalBracketHub.BroadcastHTML("non-existent-tID", "<div>updated</div>")
}

// liveConn is a connected WebSocket the hub can write to.
func liveConn(t *testing.T) *web.Conn {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestBracketHub_ConcurrentAccess(t *testing.T) {
	hub := handler.GlobalBracketHub
	tID := "concurrent-tID"

	var wg sync.WaitGroup
	numGoroutines := 10

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn := liveConn(t)
			hub.Register(tID, conn)
			hub.Broadcast(tID, map[string]string{"status": "testing"})
			hub.BroadcastHTML(tID, "<div>test</div>")
			hub.Unregister(tID, conn)
		}()
	}

	wg.Wait()
}

func TestWsBracketHandler(t *testing.T) {
	app := web.New()
	app.Use("/ws", func(c *web.Ctx) error {
		if c.IsWebSocketUpgrade() {
			return c.Next()
		}
		return web.ErrUpgradeRequired
	})
	app.Get("/ws/brackets/:tournamentId", web.WebSocket(handler.WsBracketHandler))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go app.Listener(ln)

	url := "ws://" + ln.Addr().String() + "/ws/brackets/test-tID"
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("Failed to dial websocket: %v", err)
	}
	defer conn.Close()

	waitForViewers(t, "test-tID", 1)

	// Broadcast should now hit this connection
	handler.GlobalBracketHub.Broadcast("test-tID", map[string]string{"msg": "hello"})

	// Read the message
	conn.SetReadDeadline(time.Now().Add(time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("Failed to read message: %v", err)
	}

	if string(msg) != `{"msg":"hello"}` {
		t.Errorf("Unexpected message: %s", string(msg))
	}

	// Close connection to trigger unregister
	conn.Close()
	waitForViewers(t, "test-tID", 0)

	// Stop the app
	app.Shutdown(context.Background())
}

// The flag that keeps boards cached is for the hub: viewers never see it.
func TestBracketHub_KeepBoardsFlagIsNotSent(t *testing.T) {
	room := "keep-flag-room"
	builds := 0
	cache := event.NewBoardCache[int]()
	get := func() { cache.Get(room, func() (int, error) { builds++; return builds, nil }) }

	get()
	handler.GlobalBracketHub.Broadcast(room, map[string]string{"tournament": "score_updated", "boardUnchanged": "1"})
	get()
	if builds != 1 {
		t.Fatal("a message flagged boardUnchanged keeps the cached board")
	}
	msg := map[string]string{"tournament": "score_updated"}
	handler.GlobalBracketHub.Broadcast(room, msg)
	get()
	if builds != 2 {
		t.Fatal("any other message drops the cached board")
	}
}
