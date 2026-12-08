package bun_test

import (
	"context"
	"testing"

	"table-tennis-backend/internal/domain/event"
)

// A winner that can't be moved to the next match must fail the whole score
// update, not leave a finished match with a hole in the bracket.
func TestMatchRepository_UpdateScore_FailedAdvanceRollsBack(t *testing.T) {
	f := newMatchTestFixture(t)
	ctx := context.Background()

	next, m := f.newMatch(t, "final"), f.newMatch(t, "semifinal")
	for _, match := range []*event.Match{next, m} {
		if err := f.matchRepo.Save(ctx, match); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}
	if err := setNextMatch(ctx, f, m.ID, next.ID, "A"); err != nil {
		t.Fatalf("setNextMatch: %v", err)
	}
	if _, err := f.matchRepo.DB().ExecContext(ctx, `CREATE TRIGGER fail_advance BEFORE UPDATE OF team_a_player_1_id ON matches
		BEGIN SELECT RAISE(ABORT, 'boom'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	sets := []event.MatchSet{{Number: 1, ScoreA: 11, ScoreB: 5}}
	if err := f.matchRepo.UpdateScore(ctx, m.ID, sets, event.StageRule{BestOf: 1, PointsToWin: 11, PointsMargin: 2}, false); err == nil {
		t.Fatal("expected the failed advance to be reported")
	}

	got, err := f.matchRepo.GetByID(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Status == "finished" || len(got.Sets) != 0 {
		t.Errorf("expected a rollback, got status %q with %d sets", got.Status, len(got.Sets))
	}
}
