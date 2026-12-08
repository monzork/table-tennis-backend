package match_test

import (
	"context"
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
