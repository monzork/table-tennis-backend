package tournament

import (
	"testing"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

func TestOpenSinglesStartingElo(t *testing.T) {
	entry := func(elo int16) []*player.Player { return []*player.Player{{ID: "p", SinglesElo: elo}} }
	tour := &Tournament{Events: []*event.Event{
		{Type: "singles", Participants: entry(1250)},
		{Type: "singles", AgeCategory: "open", Participants: entry(1209)},
		{Type: "singles", AgeCategory: "u13", Participants: entry(100)},
		{Type: "doubles", Participants: entry(100)},
		{Type: "singles", SkipElo: true, Participants: entry(100)},
	}}
	if got := tour.OpenSinglesStartingElo(); len(got) != 1 || got["p"] != 1209 {
		t.Errorf("got %v", got)
	}
}
