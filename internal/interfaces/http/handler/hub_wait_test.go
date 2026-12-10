package handler_test

import (
	"testing"
	"time"

	"table-tennis-backend/internal/interfaces/http/handler"
)

// waitForViewers blocks until the room has n registered viewers, so a test
// broadcasts only once the server has seen its connection.
func waitForViewers(t *testing.T, room string, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for handler.GlobalBracketHub.Viewers(room) != n {
		if time.Now().After(deadline) {
			t.Fatalf("room %q: want %d viewers, have %d", room, n, handler.GlobalBracketHub.Viewers(room))
		}
		time.Sleep(time.Millisecond)
	}
}
