package handler

import "time"

// Viewers is the number of connections registered in a room. It exists for
// tests, which wait for a viewer to be registered instead of sleeping.
func (h *BracketHub) Viewers(room string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients[room])
}

// SetWsKeepalive shortens the ping interval and pong wait for a test and
// returns the function that puts them back.
func SetWsKeepalive(ping, wait time.Duration) (restore func()) {
	p, w := wsPingInterval, wsPongWait
	wsPingInterval, wsPongWait = ping, wait
	return func() { wsPingInterval, wsPongWait = p, w }
}
