package tournament_test

import (
	"context"
	"testing"
	"time"

	"table-tennis-backend/internal/application/tournament"
	subEvent "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentDomain "table-tennis-backend/internal/domain/tournament"
)

// A table stays busy while its match is filtered out of view.
func TestBoardViewKeepsHiddenTablesBusy(t *testing.T) {
	repo := newMockEventRepo()
	a := &playerDomain.Player{ID: "p1", FirstName: "Ana", Gender: "F"}
	b := &playerDomain.Player{ID: "p2", FirstName: "Bea", Gender: "F"}
	ev, _ := subEvent.NewEvent("t1", "Singles", "singles", "elimination", "women", "", time.Now(), time.Now(), nil, 1, []*playerDomain.Player{a, b}, false)
	table := 2
	ev.Matches = []subEvent.Match{{ID: "m1", Status: subEvent.StatusInProgress, MatchType: "singles", Stage: "final", TableNumber: &table,
		TeamA: []*playerDomain.Player{a}, TeamB: []*playerDomain.Player{b}}}
	repo.events["e1"] = &tournamentDomain.Tournament{ID: "e1", NumTables: 3, Events: []*subEvent.Event{ev}}

	board, err := tournament.NewGetBoardDataUseCase(repo, newMockDivisionRepo()).View(context.Background(), "e1", tournament.BoardFilter{Query: "nobody"})
	if err != nil {
		t.Fatal(err)
	}
	if len(board.InProgress) != 0 || len(board.Tables) != 3 || !board.Tables[1].IsUsed {
		t.Errorf("cards %d, tables %+v", len(board.InProgress), board.Tables)
	}
}
