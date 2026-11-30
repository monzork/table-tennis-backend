package event

import (
	"testing"

	"table-tennis-backend/internal/domain/player"
)

func TestEloRange(t *testing.T) {
	man := &player.Player{ID: "m", Gender: "M", SinglesElo: 1800}
	woman := &player.Player{ID: "f", Gender: "F", SinglesElo: 1900}
	top := EloRange{Min: 1800, Gender: "M"}
	mid := EloRange{Min: 1150, Max: 1799}

	if !top.Accepts(man) || mid.Accepts(man) || top.Accepts(woman) {
		t.Error("1800 belongs to the men's 1800+ only, and that range takes no women")
	}
	if !(EloRange{}).Accepts(man) {
		t.Error("an unlimited range takes the hand-picked player")
	}
	if (EloRange{Min: 1800, Max: 1000}).Validate() == nil || mid.Validate() != nil {
		t.Error("only a reversed range is invalid")
	}
	pool := []*player.Player{man, woman}
	got := UnplacedPlayers([]EloSelection{{top, pool}, {mid, pool}})
	if len(got) != 1 || got[0].ID != "f" {
		t.Errorf("expected only the woman unplaced, once, got %v", got)
	}
}
