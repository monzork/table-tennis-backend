package handler_test

import (
	"context"
	"net"
	"strings"
	"sync"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"
	"time"

	"table-tennis-backend/internal/interfaces/http/handler"

	"github.com/gorilla/websocket"
)

// Scores submitted from several tables at once broadcast to the same viewers
// concurrently; the underlying socket allows only one writer at a time.
func TestBracketHub_ConcurrentBroadcastToLiveConnection(t *testing.T) {
	app := web.New(web.Config{})
	app.Get("/ws/brackets/:tournamentId", web.WebSocket(handler.WsBracketHandler))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = app.Listener(ln) }()
	defer func() { _ = app.Shutdown(context.Background()) }()

	const tID = "concurrent-live-tID"
	conn, _, err := websocket.DefaultDialer.Dial("ws://"+ln.Addr().String()+"/ws/brackets/"+tID, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond) // let the server register the connection

	const writers, perWriter = 20, 20
	payload := strings.Repeat("x", 64*1024)

	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perWriter; j++ {
				handler.GlobalBracketHub.BroadcastHTML(tID, payload)
			}
		}()
	}

	for i := 0; i < writers*perWriter; i++ {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read %d: %v", i, err)
		}
		if string(msg) != payload {
			t.Fatalf("message %d corrupted", i)
		}
	}
	wg.Wait()
}

// Every viewer of a room gets each message, in order, even with several
// viewers (they are written to in parallel).
func TestBracketHub_BroadcastReachesEveryViewerInOrder(t *testing.T) {
	app := web.New(web.Config{})
	app.Get("/ws/brackets/:tournamentId", web.WebSocket(handler.WsBracketHandler))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = app.Listener(ln) }()
	defer func() { _ = app.Shutdown(context.Background()) }()

	const room, viewers = "parallel-room", 5
	var conns []*websocket.Conn
	for i := 0; i < viewers; i++ {
		c, _, err := websocket.DefaultDialer.Dial("ws://"+ln.Addr().String()+"/ws/brackets/"+room, nil)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer c.Close()
		conns = append(conns, c)
	}
	time.Sleep(100 * time.Millisecond)

	handler.GlobalBracketHub.Broadcast(room, map[string]string{"n": "1"})
	handler.GlobalBracketHub.BroadcastHTML(room, "<tr>two</tr>")

	for i, c := range conns {
		for _, want := range []string{`{"n":"1"}`, "<tr>two</tr>"} {
			_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
			_, msg, err := c.ReadMessage()
			if err != nil || string(msg) != want {
				t.Fatalf("viewer %d: want %q, got %q (%v)", i, want, msg, err)
			}
		}
	}
}
