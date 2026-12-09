package event

import (
	"context"
	"fmt"
	"testing"

	"table-tennis-backend/internal/application/division"
	tournamentDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
)

func TestBoardFilterUpcoming(t *testing.T) {
	queue := make([]BoardCard, ScheduledLimit+5)
	for i := range queue {
		queue[i].MatchID = fmt.Sprint(i)
	}
	if got := (BoardFilter{}).Upcoming(queue); len(got) != ScheduledLimit || got[0].MatchID != "0" {
		t.Fatalf("the first %d of the queue, got %d", ScheduledLimit, len(got))
	}
	if got := (BoardFilter{ShowAll: true}).Upcoming(queue); len(got) != len(queue) {
		t.Fatalf("ShowAll lists the whole queue, got %d", len(got))
	}
	if got := (BoardFilter{Query: "x"}).Upcoming(queue); len(got) != len(queue) {
		t.Fatalf("a narrowing filter must not hide hits, got %d", len(got))
	}
	if got := (BoardFilter{}).Upcoming(queue[:3]); len(got) != 3 {
		t.Fatalf("a short queue is whole, got %d", len(got))
	}
}

// The board shares one build between screens: the queue is cut to the first
// ScheduledLimit, marking the next match never leaks into the shared build, and
// a broadcast makes the next request rebuild.
func TestGetBoardViewScheduledLimitAndSharedBuild(t *testing.T) {
	repo := newMockRepo()
	var matches []tournamentDomain.Match
	for i := 0; i < ScheduledLimit+5; i++ {
		a := &playerDomain.Player{ID: fmt.Sprintf("a%d", i), FirstName: "A", LastName: fmt.Sprint(i)}
		b := &playerDomain.Player{ID: fmt.Sprintf("b%d", i), FirstName: "B", LastName: fmt.Sprint(i)}
		matches = append(matches, tournamentDomain.Match{ID: fmt.Sprintf("m%d", i), Status: tournamentDomain.StatusScheduled, MatchType: "singles", Stage: "group",
			TeamA: []*playerDomain.Player{a}, TeamB: []*playerDomain.Player{b}})
	}
	repo.events["t1"] = &tournamentDomain.Event{ID: "t1", Name: "First", Type: "singles", Matches: matches}
	uc := NewGetBoardViewUseCase(NewGetTournamentByIDUseCase(repo), division.NewDivisionUseCase(&mockDivisionRepo{}))
	ctx := context.Background()

	view, err := uc.Execute(ctx, "t1", BoardFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Scheduled) != ScheduledLimit || len(view.ScheduledAll) != ScheduledLimit+5 || view.ScheduledTotal != ScheduledLimit+5 {
		t.Fatalf("limit %d, all %d, total %d", len(view.Scheduled), len(view.ScheduledAll), view.ScheduledTotal)
	}
	if !view.Scheduled[0].NextUp {
		t.Error("the first of the queue is next up")
	}
	if all, _ := uc.Execute(ctx, "t1", BoardFilter{ShowAll: true}); len(all.Scheduled) != ScheduledLimit+5 {
		t.Errorf("ShowAll lists every scheduled match, got %d", len(all.Scheduled))
	}
	if n := countNextUp(uc, t); n != 1 {
		t.Errorf("marking the next match must not leak into the shared build; %d marked", n)
	}

	repo.events["t1"] = &tournamentDomain.Event{ID: "t1", Name: "Second", Type: "singles"}
	if v, _ := uc.Execute(ctx, "t1", BoardFilter{}); v.Event.Name != "First" {
		t.Error("within the cache window a second screen is served the shared build")
	}
	InvalidateBoards("t1") // what a broadcast does
	if v, _ := uc.Execute(ctx, "t1", BoardFilter{}); v.Event.Name != "Second" {
		t.Error("after a broadcast the board is rebuilt")
	}
}

func countNextUp(uc *GetBoardViewUseCase, t *testing.T) int {
	view, err := uc.Execute(context.Background(), "t1", BoardFilter{ShowAll: true})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range view.Scheduled {
		if c.NextUp {
			n++
		}
	}
	return n
}
