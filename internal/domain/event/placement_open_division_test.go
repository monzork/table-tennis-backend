package event

import (
	"testing"

	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/player"
)

func TestPlacementResults_OpenCategoryUsesMajorityGenderDivision(t *testing.T) {
	top := int16(2000)
	divisions := []*division.Division{
		{ID: "w", Gender: "F", Category: "both", MinElo: 1300, PlacementEloMultiplier: 0.5},
		{ID: "m", Gender: "M", Category: "both", MinElo: 1300, MaxElo: &top, PlacementEloMultiplier: 1},
	}
	// The champion is the one woman in a mostly male field.
	woman := &player.Player{ID: "f1", Gender: "F", SinglesElo: 1835}
	man := &player.Player{ID: "m1", Gender: "M", SinglesElo: 1500}
	other := &player.Player{ID: "m2", Gender: "M", SinglesElo: 1400}
	ev := &Event{
		Type: "singles", Format: "elimination", EventCategory: "open", UseGenderDivisions: true,
		Participants: []*player.Player{woman, man, other},
		Matches: []Match{{Stage: "final", Status: "finished", WinnerTeam: "A",
			TeamA: []*player.Player{woman}, TeamB: []*player.Player{man}}},
	}

	if got := PlacementResults(ev, divisions)["f1"].BonusElo; got != 32 {
		t.Errorf("expected the men's division bonus of 32, got %v", got)
	}
	if got := majorityGender([]*player.Player{woman, man}); got != "" {
		t.Errorf("a tie has no majority, got %q", got)
	}
}
