package bun_test

import (
	"context"
	"errors"
	"testing"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"github.com/google/uuid"
)

var bestOfOne = event.StageRule{BestOf: 1, PointsToWin: 11, PointsMargin: 2}

func win(a, b int) []event.MatchSet { return []event.MatchSet{{Number: 1, ScoreA: a, ScoreB: b}} }

// Re-scoring a decided rubber so that nobody has won must take the winner off
// both the rubber and its team tie.
func TestMatchRepository_UndecidedOutcomeClearsWinner(t *testing.T) {
	f := newMatchTestFixture(t)
	ctx := context.Background()

	parent := f.newMatch(t, "final")
	parent.MatchType = "teams"
	if err := f.matchRepo.Save(ctx, parent); err != nil {
		t.Fatal(err)
	}
	cmd := event.CreateSubMatchesCommand{
		ParentMatchID: parent.ID, EventID: f.tournament.ID, Stage: "final", TeamFormat: "olympic",
		TeamAPlayers: []string{f.players[0].ID, f.players[1].ID}, TeamBPlayers: []string{f.players[2].ID, f.players[3].ID},
	}
	if err := f.matchRepo.CreateSubMatches(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	subs, err := f.matchRepo.GetSubMatches(ctx, parent.ID)
	if err != nil || len(subs) != 5 {
		t.Fatalf("subs: %d %v", len(subs), err)
	}
	for i := 0; i < 3; i++ {
		if err := f.matchRepo.UpdateScore(ctx, subs[i].ID, win(11, 5), bestOfOne, false); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := f.matchRepo.GetByID(ctx, parent.ID); got.WinnerTeam != "A" || got.Status != "finished" {
		t.Fatalf("tie should be decided, got %q/%q", got.Status, got.WinnerTeam)
	}

	// The third rubber is corrected to an unfinished score.
	if err := f.matchRepo.UpdateScore(ctx, subs[2].ID, win(3, 2), bestOfOne, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.matchRepo.GetByID(ctx, subs[2].ID); got.WinnerTeam != "" || got.Status != "in_progress" {
		t.Errorf("rubber kept a stale winner: %q/%q", got.Status, got.WinnerTeam)
	}
	if got, _ := f.matchRepo.GetByID(ctx, parent.ID); got.WinnerTeam != "" || got.Status != "in_progress" {
		t.Errorf("tie kept a stale winner: %q/%q", got.Status, got.WinnerTeam)
	}
}

// Once the next match has started its players are fixed: a result that would
// change them is refused and rolled back.
func TestMatchRepository_ChangingWinnerAfterNextMatchStartedIsRefused(t *testing.T) {
	f := newMatchTestFixture(t)
	ctx := context.Background()

	next, m := f.newMatch(t, "final"), f.newMatch(t, "semifinal")
	for _, x := range []*event.Match{next, m} {
		if err := f.matchRepo.Save(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	if err := setNextMatch(ctx, f, m.ID, next.ID, "A"); err != nil {
		t.Fatal(err)
	}
	if err := f.matchRepo.UpdateScore(ctx, m.ID, win(11, 5), bestOfOne, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.matchRepo.DB().ExecContext(ctx, `UPDATE matches SET status = 'in_progress' WHERE id = ?`, next.ID); err != nil {
		t.Fatal(err)
	}

	// Same winner again is harmless.
	if err := f.matchRepo.UpdateScore(ctx, m.ID, win(11, 7), bestOfOne, false); err != nil {
		t.Fatalf("re-confirming the same winner: %v", err)
	}
	// A different winner is not.
	err := f.matchRepo.UpdateScore(ctx, m.ID, win(5, 11), bestOfOne, false)
	if !errors.Is(err, event.ErrNextMatchStarted) {
		t.Fatalf("expected ErrNextMatchStarted, got %v", err)
	}
	// Neither is taking the result back.
	if err := f.matchRepo.UpdateScore(ctx, m.ID, win(3, 2), bestOfOne, false); !errors.Is(err, event.ErrNextMatchStarted) {
		t.Fatalf("expected ErrNextMatchStarted when undoing, got %v", err)
	}
	if got, _ := f.matchRepo.GetByID(ctx, m.ID); got.WinnerTeam != "A" || got.Status != "finished" {
		t.Errorf("the refused change must roll back, got %q/%q", got.Status, got.WinnerTeam)
	}
}

// A doubles winner takes both pair members into the next match.
func TestMatchRepository_DoublesWinnerAdvancesAsAPair(t *testing.T) {
	f := newMatchTestFixture(t)
	ctx := context.Background()

	next, m := f.newMatch(t, "final"), f.newMatch(t, "semifinal")
	m.MatchType, next.MatchType = "doubles", "doubles"
	m.TeamA, m.TeamB = []*player.Player{f.players[0], f.players[1]}, []*player.Player{f.players[2], f.players[3]}
	next.TeamA, next.TeamB = []*player.Player{f.players[2]}, []*player.Player{f.players[3]}
	for _, x := range []*event.Match{next, m} {
		x.ID = uuid.NewString()
		if err := f.matchRepo.Save(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	if err := setNextMatch(ctx, f, m.ID, next.ID, "B"); err != nil {
		t.Fatal(err)
	}
	if err := f.matchRepo.UpdateScore(ctx, m.ID, win(5, 11), bestOfOne, false); err != nil {
		t.Fatal(err)
	}
	got, err := f.matchRepo.GetByID(ctx, next.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TeamB) != 2 || got.TeamB[0].ID != f.players[2].ID || got.TeamB[1].ID != f.players[3].ID {
		t.Errorf("both members of the winning pair should be seated, got %+v", got.TeamB)
	}
}
