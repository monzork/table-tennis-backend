package handler_test

import (
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"table-tennis-backend/internal/interfaces/http/handler"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v2"
	fiberws "github.com/gofiber/websocket/v2"
)

// Scores submitted from several tables at once broadcast to the same viewers
// concurrently; the underlying socket allows only one writer at a time.
func TestBracketHub_ConcurrentBroadcastToLiveConnection(t *testing.T) {
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Get("/ws/brackets/:tournamentId", fiberws.New(handler.WsBracketHandler))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = app.Listener(ln) }()
	defer func() { _ = app.Shutdown() }()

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
