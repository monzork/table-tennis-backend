package handler

import (
	"encoding/json"
	"maps"
	"sync"
	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/interfaces/http/web"
	"time"
)

// BracketHub manages WebSocket connections per event ID.
// Clients subscribe to a event and receive "reload" tournaments when scores change.
type BracketHub struct {
	mu      sync.RWMutex
	clients map[string]map[*web.Conn]*wsClient // tournamentID → set of connections
}

// wsClient serializes writes to one connection: the socket allows only one
// writer at a time, and broadcasts arrive from concurrent request handlers.
type wsClient struct {
	mu     sync.Mutex
	closed bool // set once the connection must no longer be written to
}

// wsWriteTimeout bounds how long a stalled viewer can hold up a broadcast.
const wsWriteTimeout = 5 * time.Second

func (c *wsClient) write(conn *web.Conn, payload []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	err := conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	if err == nil {
		err = conn.WriteMessage(web.TextMessage, payload)
	}
	if err != nil {
		// A failed write leaves the socket unusable; closing it ends the
		// handler's read loop, which unregisters the viewer.
		c.closed = true
		_ = conn.Close()
	}
}

var GlobalBracketHub = &BracketHub{
	clients: make(map[string]map[*web.Conn]*wsClient),
}

func (h *BracketHub) Register(tournamentID string, conn *web.Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[tournamentID] == nil {
		h.clients[tournamentID] = make(map[*web.Conn]*wsClient)
	}
	h.clients[tournamentID][conn] = &wsClient{}
}

// Unregister removes a connection. Once it returns no broadcast is writing to
// conn or will, so the caller may release it.
func (h *BracketHub) Unregister(tournamentID string, conn *web.Conn) {
	client := h.remove(tournamentID, conn)
	if client == nil {
		return
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	client.closed = true
}

func (h *BracketHub) remove(tournamentID string, conn *web.Conn) *wsClient {
	h.mu.Lock()
	defer h.mu.Unlock()
	conns := h.clients[tournamentID]
	client := conns[conn]
	delete(conns, conn)
	if len(conns) == 0 {
		delete(h.clients, tournamentID)
	}
	return client
}

// keepBoardsKey, set on a message, says the change leaves every board as it
// was (a live point that wins no set), so cached boards stay valid. It is for
// the hub only and is not sent on.
const keepBoardsKey = "boardUnchanged"

// Broadcast sends a JSON message to all clients watching a specific event.
func (h *BracketHub) Broadcast(tournamentID string, tournament map[string]string) {
	keep := tournament[keepBoardsKey] != ""
	if keep {
		tournament = maps.Clone(tournament)
		delete(tournament, keepBoardsKey)
	}
	payload, err := json.Marshal(tournament)
	if err != nil {
		return
	}
	h.broadcastRaw(tournamentID, payload, keep)
}

// BroadcastHTML sends a raw HTML string to all clients for HTMX out-of-band swaps.
func (h *BracketHub) BroadcastHTML(tournamentID string, html string) {
	h.broadcastRaw(tournamentID, []byte(html), false)
}

func (h *BracketHub) broadcastRaw(tournamentID string, payload []byte, keepBoards bool) {
	// A change is being announced, so a board built before it is out of date.
	// Dropped before the screens are told, so their reload builds a fresh one.
	if !keepBoards {
		event.InvalidateBoards(tournamentID)
	}

	// Snapshot under the lock so slow writes don't block Register/Unregister.
	h.mu.RLock()
	targets := make(map[*web.Conn]*wsClient, len(h.clients[tournamentID]))
	for conn, client := range h.clients[tournamentID] {
		targets[conn] = client
	}
	h.mu.RUnlock()

	// One writer per viewer, so a stalled viewer holds up only itself (up to
	// wsWriteTimeout) instead of everyone queued behind it. Waiting here keeps
	// consecutive broadcasts in order for each viewer.
	var wg sync.WaitGroup
	for conn, client := range targets {
		wg.Go(func() { client.write(conn, payload) })
	}
	wg.Wait()
}

// A viewer that stays silent is pinged every wsPingInterval so proxies in
// front of the server (Cloudflare, Render) don't drop the idle socket, and is
// dropped itself when nothing, not even a pong, arrives within wsPongWait.
// Variables so tests can shorten them.
var (
	wsPingInterval = 25 * time.Second
	wsPongWait     = 60 * time.Second
)

// WsBracketHandler serves /ws/brackets/:tournamentId.
func WsBracketHandler(r *web.Ctx, c *web.Conn) {
	tournamentID := r.Params("tournamentId")
	GlobalBracketHub.Register(tournamentID, c)
	defer GlobalBracketHub.Unregister(tournamentID, c)

	// Any frame from the viewer, browsers answer pings with a pong on their
	// own, proves it is alive and pushes the deadline out.
	// Read once: a connection keeps the timings it started with.
	pingEvery, pongWait := wsPingInterval, wsPongWait
	extend := func() error { return c.SetReadDeadline(time.Now().Add(pongWait)) }
	_ = extend()
	c.SetPongHandler(func(string) error { return extend() })

	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(pingEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				// WriteControl may run alongside the hub's writes. A failed
				// ping closes the socket, which ends the read loop below.
				if err := c.WriteControl(web.PingMessage, nil, time.Now().Add(wsWriteTimeout)); err != nil {
					_ = c.Close()
					return
				}
			}
		}
	}()

	for {
		if _, _, err := c.ReadMessage(); err != nil {
			break
		}
		_ = extend()
	}
}
