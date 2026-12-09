package tournament_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/tournament"
	eventdomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentdomain "table-tennis-backend/internal/domain/tournament"
)

// A table stays busy while its match is filtered out of view.
func TestBoardViewKeepsHiddenTablesBusy(t *testing.T) {
	repo := newMockEventRepo()
	a := &playerDomain.Player{ID: "p1", FirstName: "Ana", Gender: "F"}
	b := &playerDomain.Player{ID: "p2", FirstName: "Bea", Gender: "F"}
	ev, _ := eventdomain.NewEvent("t1", "Singles", "singles", "elimination", "women", "", time.Now(), time.Now(), nil, 1, []*playerDomain.Player{a, b}, false)
	table := 2
	ev.Matches = []eventdomain.Match{{ID: "m1", Status: eventdomain.StatusInProgress, MatchType: "singles", Stage: "final", TableNumber: &table,
		TeamA: []*playerDomain.Player{a}, TeamB: []*playerDomain.Player{b}}}
	repo.events["e1"] = &tournamentdomain.Tournament{ID: "e1", NumTables: 3, Events: []*eventdomain.Event{ev}}

	board, err := tournament.NewGetBoardDataUseCase(repo, newMockDivisionRepo()).View(context.Background(), "e1", tournament.BoardFilter{Query: "nobody"})
	if err != nil {
		t.Fatal(err)
	}
	if len(board.InProgress) != 0 || len(board.Tables) != 3 || !board.Tables[1].IsUsed {
		t.Errorf("cards %d, tables %+v", len(board.InProgress), board.Tables)
	}
}

// The tournament board cuts the queue to the first matches, counts all of them,
// and is rebuilt after a broadcast to its room.
func TestBoardViewScheduledLimitAndRebuild(t *testing.T) {
	repo := newMockEventRepo()
	ev, _ := eventdomain.NewEvent("t1", "Singles", "singles", "elimination", "open", "", time.Now(), time.Now(), nil, 1, nil, false)
	for i := 0; i < event.ScheduledLimit+3; i++ {
		a := &playerDomain.Player{ID: fmt.Sprintf("a%d", i), FirstName: "A"}
		b := &playerDomain.Player{ID: fmt.Sprintf("b%d", i), FirstName: "B"}
		ev.Matches = append(ev.Matches, eventdomain.Match{ID: fmt.Sprintf("m%d", i), Status: eventdomain.StatusScheduled, MatchType: "singles", Stage: "group",
			TeamA: []*playerDomain.Player{a}, TeamB: []*playerDomain.Player{b}})
	}
	repo.events["e1"] = &tournamentdomain.Tournament{ID: "e1", Name: "First", NumTables: 2, Events: []*eventdomain.Event{ev}}
	uc := tournament.NewGetBoardDataUseCase(repo, newMockDivisionRepo())
	ctx := context.Background()

	b, err := uc.View(ctx, "e1", tournament.BoardFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Scheduled) != event.ScheduledLimit || len(b.ScheduledAll) != event.ScheduledLimit+3 || b.ScheduledTotal != event.ScheduledLimit+3 {
		t.Fatalf("limit %d, all %d, total %d", len(b.Scheduled), len(b.ScheduledAll), b.ScheduledTotal)
	}

	repo.events["e1"] = &tournamentdomain.Tournament{ID: "e1", Name: "Second", NumTables: 2, Events: []*eventdomain.Event{ev}}
	if b, _ = uc.View(ctx, "e1", tournament.BoardFilter{}); b.Tournament.Name != "First" {
		t.Error("within the cache window a second screen is served the shared build")
	}
	event.InvalidateBoards("tournament_e1")
	if b, _ = uc.View(ctx, "e1", tournament.BoardFilter{}); b.Tournament.Name != "Second" {
		t.Error("after a broadcast to the tournament's room the board is rebuilt")
	}
}
