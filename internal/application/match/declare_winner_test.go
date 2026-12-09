package match_test

import (
	"context"
	"errors"
	"testing"

	"table-tennis-backend/internal/application/match"
	"table-tennis-backend/internal/domain/event"
)

func TestDeclareWinnerNeedsASide(t *testing.T) {
	uc := &match.UpdateMatchScoreUseCase{} // rejected before anything is touched
	for _, winner := range []string{"", "x", "a"} {
		if err := uc.DeclareWinner(context.Background(), &event.Match{ID: "m"}, winner); err == nil {
			t.Errorf("%q accepted", winner)
		}
	}
}

// A valid winner finishes the match, and a group result resyncs the knockout;
// a failed resync is only logged, the match stays finished.
func TestDeclareWinnerFinishesAndResyncsGroup(t *testing.T) {
	uc := match.NewUpdateMatchScoreUseCase(newMockMatchRepo(), nil)
	var resynced []string
	uc.OnGroupResult = func(_ context.Context, eventID string) error {
		resynced = append(resynced, eventID)
		return errors.New("redraw failed")
	}
	ctx := context.Background()

	if err := uc.DeclareWinner(ctx, &event.Match{ID: "m1", EventID: "e1", Stage: "group"}, "A"); err != nil {
		t.Fatalf("a failed resync must not fail the result: %v", err)
	}
	if err := uc.DeclareWinner(ctx, &event.Match{ID: "m2", EventID: "e1", Stage: "knockout"}, "B"); err != nil {
		t.Fatal(err)
	}
	if len(resynced) != 1 || resynced[0] != "e1" {
		t.Errorf("only the group result resyncs the knockout, got %v", resynced)
	}
}
