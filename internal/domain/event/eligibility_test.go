package event

import (
	"testing"

	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/player"
)

func TestEligibility(t *testing.T) {
	man := &player.Player{ID: "m", Gender: "M", SinglesElo: 1200, DoublesElo: 800}
	woman := &player.Player{ID: "f", Gender: "F", SinglesElo: 1200, DoublesElo: 1200}
	all := []*player.Player{man, woman}
	band := &division.Division{MinElo: 1000, MaxElo: new(int16(1500))}

	if got := (Eligibility{Gender: "F"}).Players(all, nil); len(got) != 1 || got[0] != woman {
		t.Errorf("gender filter: got %v", got)
	}
	if got := (Eligibility{}).Players(all, []*division.Division{band}); len(got) != 2 {
		t.Errorf("singles rating: want both in the band, got %d", len(got))
	}
	if got := (Eligibility{Doubles: true}).InDivision(all, band); len(got) != 1 || got[0] != woman {
		t.Errorf("doubles must use the doubles rating: got %v", got)
	}
}
