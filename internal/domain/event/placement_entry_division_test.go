package event

import (
	"testing"

	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/player"
)

// Recalculating must pay the division the field entered in, even though the
// champion has since been rated into the one above.
func TestRatePeriodPaysEntryDivisionBonus(t *testing.T) {
	top := int16(2000)
	divisions := []*division.Division{
		{ID: "d1", Category: "both", Gender: "M", MinElo: 2000, PlacementEloMultiplier: 0.5},
		{ID: "d2", Category: "both", Gender: "M", MinElo: 1300, MaxElo: &top, PlacementEloMultiplier: 1},
	}
	champ := &player.Player{ID: "a", Gender: "M", SinglesElo: 2039}
	other := &player.Player{ID: "b", Gender: "M", SinglesElo: 1729}
	ev := &Event{
		Type: "singles", Format: "elimination", EventCategory: "open", UseGenderDivisions: true,
		Participants: []*player.Player{champ, other},
		Matches: []Match{{ID: "m", MatchType: "singles", Stage: "final", Status: "finished", WinnerTeam: "A",
			TeamA: []*player.Player{{ID: "a"}}, TeamB: []*player.Player{{ID: "b"}}}},
	}
	before, beforeOther := int16(1940), int16(1607)
	got := RatePeriod(ev, []ParticipantSnapshot{
		{PlayerID: "a", EloBeforeSingles: &before},
		{PlayerID: "b", EloBeforeSingles: &beforeOther},
	}, divisions)

	if bonus := got.Placements["a"].BonusElo; bonus != 32 {
		t.Errorf("champion bonus = %v, want 32", bonus)
	}
	if champ.SinglesElo != 2039 {
		t.Errorf("participant rating overwritten: %d", champ.SinglesElo)
	}
}
