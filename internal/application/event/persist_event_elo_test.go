package event

import (
	"context"
	"testing"

	tournamentDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
)

// A player in two events of one tournament (both snapshotted at 1000) keeps
// both results, whichever is finished first, and re-running one doesn't stack.
func TestPersistEventElo_SiblingEventsAccumulate(t *testing.T) {
	for _, order := range [][]int16{{30, -10}, {-10, 30}} {
		repo, playerRepo := newMockRepo(), newMockPlayerRepo()
		playerRepo.players["p1"] = &playerDomain.Player{ID: "p1", SinglesElo: 1000}
		ev := &tournamentDomain.Event{ID: "t1", Participants: []*playerDomain.Player{{ID: "p1"}}}
		before := int16(1000)
		snap := []tournamentDomain.ParticipantSnapshot{{PlayerID: "p1", EloBeforeSingles: &before}}
		run := func(snap []tournamentDomain.ParticipantSnapshot, change int16) {
			if err := persistEventElo(context.Background(), repo, playerRepo, ev, snap, map[string]tournamentDomain.EloChange{"p1": {Singles: change}}); err != nil {
				t.Fatal(err)
			}
		}

		run(snap, order[0])
		run(snap, order[1])
		if got := playerRepo.players["p1"].SinglesElo; got != 1020 {
			t.Fatalf("order %v: expected 1020, got %d", order, got)
		}

		after := before + order[1]
		snap[0].EloAfterSingles = &after
		run(snap, order[1])
		if got := playerRepo.players["p1"].SinglesElo; got != 1020 {
			t.Fatalf("order %v: recalculation stacked, got %d", order, got)
		}
	}
}
