package tournament

import (
	"testing"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

func TestPlayerCount(t *testing.T) {
	a, b, c := &player.Player{ID: "a"}, &player.Player{ID: "b"}, &player.Player{ID: "c"}
	tourney := &Tournament{Events: []*event.Event{
		{Participants: []*player.Player{a, b}},
		{Participants: []*player.Player{a}, Teams: []*event.Team{{Players: []*player.Player{b, c}}}},
	}}
	if got := tourney.PlayerCount(); got != 3 {
		t.Errorf("got %d, want 3", got)
	}
}
