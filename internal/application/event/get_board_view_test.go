package event

import (
	"context"
	"errors"
	"slices"
	playerDomain "table-tennis-backend/internal/domain/player"
	"testing"

	"table-tennis-backend/internal/application/division"
	divisionDomain "table-tennis-backend/internal/domain/division"
	tournamentDomain "table-tennis-backend/internal/domain/event"
)

func TestGetBoardViewUseCase_Execute(t *testing.T) {
	t.Run("happy path aggregates event, divisions, and cards", func(t *testing.T) {
		repo := newMockRepo()
		repo.events["t1"] = &tournamentDomain.Event{ID: "t1", Groups: []tournamentDomain.Group{{ID: "g1"}}}
		divRepo := &mockDivisionRepo{divisions: []*divisionDomain.Division{{ID: "d1", Name: "Open"}}}
		getByID := NewGetTournamentByIDUseCase(repo)
		divisionUC := division.NewDivisionUseCase(divRepo)
		uc := NewGetBoardViewUseCase(getByID, divisionUC)

		view, err := uc.Execute(context.Background(), "t1", BoardFilter{})
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if view.Event.ID != "t1" {
			t.Errorf("expected event t1, got %s", view.Event.ID)
		}
		cards := []BoardCard{{DivisionName: "Open"}, {}, {DivisionName: "First"}, {DivisionName: "Open"}}
		names := DistinctNames(cards, func(c BoardCard) string { return c.DivisionName })
		if !slices.Equal(names, []string{"First", "Open"}) {
			t.Errorf("division filter options: %v", names)
		}
	})

	t.Run("event error propagates", func(t *testing.T) {
		repo := newMockRepo()
		repo.getErr = errors.New("db error")
		divRepo := &mockDivisionRepo{}
		getByID := NewGetTournamentByIDUseCase(repo)
		divisionUC := division.NewDivisionUseCase(divRepo)
		uc := NewGetBoardViewUseCase(getByID, divisionUC)

		_, err := uc.Execute(context.Background(), "missing", BoardFilter{})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("filters applied when query or divs present", func(t *testing.T) {
		repo := newMockRepo()
		a := &playerDomain.Player{ID: "p1", FirstName: "Ana"}
		b := &playerDomain.Player{ID: "p2", FirstName: "Bea"}
		repo.events["t1"] = &tournamentDomain.Event{ID: "t1", Type: "singles", Participants: []*playerDomain.Player{a, b},
			Matches: []tournamentDomain.Match{{ID: "m1", Status: tournamentDomain.StatusInProgress, MatchType: "singles", Stage: "final",
				TeamA: []*playerDomain.Player{a}, TeamB: []*playerDomain.Player{b}}}}
		divRepo := &mockDivisionRepo{}
		getByID := NewGetTournamentByIDUseCase(repo)
		divisionUC := division.NewDivisionUseCase(divRepo)
		uc := NewGetBoardViewUseCase(getByID, divisionUC)

		for q, want := range map[string]int{"ana": 1, "nobody": 0} {
			view, err := uc.Execute(context.Background(), "t1", BoardFilter{Query: q})
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(view.InProgress) != want {
				t.Errorf("%q: %d cards in progress, want %d", q, len(view.InProgress), want)
			}
		}
	})
}
