package event

import (
	"testing"
	"time"

	"table-tennis-backend/internal/domain/player"
)

func TestRatePeriod_SinglesFromStartingRatings(t *testing.T) {
	mk := func(id string, elo int16) *player.Player {
		return &player.Player{ID: id, SinglesElo: elo, DoublesElo: 900}
	}
	a, b, c := mk("a", 1500), mk("b", 1500), mk("c", 1500) // current ratings, ignored in favour of the snapshots
	start := int16(1000)
	snaps := []ParticipantSnapshot{
		{PlayerID: "a", EloBeforeSingles: &start, EloBeforeDoubles: &start},
		{PlayerID: "b", EloBeforeSingles: &start},
		{PlayerID: "c", EloBeforeSingles: &start},
		{PlayerID: "gone", EloBeforeSingles: &start},
	}
	early, late := time.Now(), time.Now().Add(time.Minute)
	match := func(id string, at *time.Time, x, y *player.Player, forfeit bool) Match {
		return Match{ID: id, MatchType: "singles", Stage: "group", Status: "finished", WinnerTeam: "A", UpdatedAt: at,
			TeamA: []*player.Player{x}, TeamB: []*player.Player{y}, IsForfeit: forfeit}
	}
	ev := &Event{ID: "e", Format: "elimination", Participants: []*player.Player{a, b, c}, Matches: []Match{
		match("walkover", &late, a, c, true),
		match("played", &early, a, b, false),
		{ID: "unplayed", MatchType: "singles"},
		{ID: "team", MatchType: "teams", WinnerTeam: "A"},
	}}

	got := RatePeriod(ev, snaps, nil)

	// 16 for the played match; the walkover gives the winner nothing.
	if got.Changes["a"].Singles != 16 || got.Changes["b"].Singles != -16 || got.Changes["c"].Singles != -16 {
		t.Errorf("unexpected changes %+v", got.Changes)
	}
	if len(got.MatchDeltas) != 2 || got.MatchDeltas[0].MatchID != "played" || *got.MatchDeltas[1].DeltaA != 0 {
		t.Errorf("expected two deltas in play order, got %+v", got.MatchDeltas)
	}
}

func TestRatePeriod_DoublesFinalWithUnsnapshottedPlayers(t *testing.T) {
	mk := func(id string) *player.Player { return &player.Player{ID: id, SinglesElo: 1000, DoublesElo: 1000} }
	a1, b, c, d := mk("a"), mk("b"), mk("c"), mk("d")
	match := Match{ID: "f", MatchType: "doubles", Stage: "final", Status: "finished", WinnerTeam: "B",
		TeamA: []*player.Player{a1, b}, TeamB: []*player.Player{c, d}}
	ev := &Event{ID: "e", Type: "doubles", Format: "elimination", Matches: []Match{match}}

	got := RatePeriod(ev, nil, nil)

	// 16 from the match plus the 64 champion / 32 runner-up bonus.
	if got.Changes["c"].Doubles != 80 || got.Changes["a"].Doubles != 16 || got.Changes["a"].Singles != 0 {
		t.Errorf("unexpected changes %+v", got.Changes)
	}
	if got.Placements["c"].Placement != PlacementChampion {
		t.Errorf("unexpected placements %+v", got.Placements)
	}

	// A walkover won by side B reverts that side only.
	ev.Matches[0].IsForfeit, ev.Matches[0].Stage = true, "group"
	for _, p := range []*player.Player{a1, b, c, d} {
		p.SinglesElo, p.DoublesElo = 1000, 1000 // the first run used them as scratch
	}
	if got := RatePeriod(ev, nil, nil); got.Changes["c"].Doubles != 0 || got.Changes["a"].Doubles != -16 {
		t.Errorf("unexpected forfeit changes %+v", got.Changes)
	}
}
