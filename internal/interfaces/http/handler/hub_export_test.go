package handler

// Viewers is the number of connections registered in a room. It exists for
// tests, which wait for a viewer to be registered instead of sleeping.
func (h *BracketHub) Viewers(room string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients[room])
}
