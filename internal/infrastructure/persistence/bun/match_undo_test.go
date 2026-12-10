package bun_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

func (f *matchTestFixture) tieWithRubbers(t *testing.T) (*event.Match, []*event.Match) {
	t.Helper()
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
	return parent, subs
}

func TestMatchRepository_ResetMatchIsCoherentUndo(t *testing.T) {
	d5, dm5 := 5.0, -5.0
	f := newMatchTestFixture(t)
	ctx := context.Background()
	parent, subs := f.tieWithRubbers(t)
	for i := 0; i < 3; i++ {
		if err := f.matchRepo.UpdateScore(ctx, subs[i].ID, win(11, 5), bestOfOne, i == 2); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := f.matchRepo.GetByID(ctx, parent.ID); got.WinnerTeam != "A" {
		t.Fatalf("tie should be decided, got %q", got.WinnerTeam)
	}
	if err := f.matchRepo.UpdateEloDeltas(ctx, []event.EloDeltaUpdate{{MatchID: subs[2].ID, DeltaA: &d5, DeltaB: &dm5}}); err != nil {
		t.Fatal(err)
	}
	if err := f.matchRepo.ProposeScore(ctx, subs[2].ID, win(11, 1), f.players[0].ID, bestOfOne); err != nil {
		t.Fatal(err)
	}

	if err := f.matchRepo.ResetMatch(ctx, subs[2].ID); err != nil {
		t.Fatal(err)
	}

	got, _ := f.matchRepo.GetByID(ctx, subs[2].ID)
	if got.Status != "scheduled" || got.WinnerTeam != "" || got.IsForfeit || got.EloDeltaA != nil || got.EloDeltaB != nil {
		t.Errorf("rubber not fully reset: %+v", got)
	}
	var proposed int
	if err := f.matchRepo.DB().NewSelect().TableExpr("matches").ColumnExpr("count(*)").
		Where("id = ? AND (proposed_sets IS NOT NULL OR proposed_by_player_id IS NOT NULL OR proposed_at IS NOT NULL)", subs[2].ID).
		Scan(ctx, &proposed); err != nil || proposed != 0 {
		t.Errorf("proposal not cleared: %d %v", proposed, err)
	}
	if tie, _ := f.matchRepo.GetByID(ctx, parent.ID); tie.WinnerTeam != "" || tie.Status == "finished" {
		t.Errorf("tie still decided after resetting a rubber: %q/%q", tie.Status, tie.WinnerTeam)
	}
}

func TestMatchRepository_DoubleForfeitedRubberCannotStrandTie(t *testing.T) {
	f := newMatchTestFixture(t)
	ctx := context.Background()
	parent, subs := f.tieWithRubbers(t)
	// 2-1 to A with the other two rubbers dead: A takes the tie.
	for i := 0; i < 2; i++ {
		if err := f.matchRepo.UpdateScore(ctx, subs[i].ID, win(11, 5), bestOfOne, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.matchRepo.UpdateScore(ctx, subs[2].ID, win(5, 11), bestOfOne, false); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{3, 4} {
		if err := f.matchRepo.DoubleForfeit(ctx, subs[i].ID); err != nil {
			t.Fatal(err)
		}
	}
	tie, _ := f.matchRepo.GetByID(ctx, parent.ID)
	if tie.Status != "finished" || tie.WinnerTeam != "A" {
		t.Errorf("tie should go to the side with more wins, got %q/%q", tie.Status, tie.WinnerTeam)
	}
	if dead, _ := f.matchRepo.GetByID(ctx, subs[3].ID); dead.Status != event.StatusDoubleForfeit || dead.WinnerTeam != "" {
		t.Errorf("dead rubber: %q/%q", dead.Status, dead.WinnerTeam)
	}
}

func TestMatchRepository_CannotChangeResultOnceLaterRoundStarted(t *testing.T) {
	f := newMatchTestFixture(t)
	ctx := context.Background()

	semi := f.newMatch(t, "semifinal")
	if err := f.matchRepo.Save(ctx, semi); err != nil {
		t.Fatal(err)
	}
	if err := f.matchRepo.UpdateScore(ctx, semi.ID, win(11, 5), bestOfOne, false); err != nil {
		t.Fatal(err)
	}
	final := f.newMatch(t, "final")
	final.TeamB = []*player.Player{f.players[2]}
	if err := f.matchRepo.Save(ctx, final); err != nil {
		t.Fatal(err)
	}

	// Later match still scheduled: the winner may change.
	// Once it is under way, the semifinal result is frozen.
	if err := f.matchRepo.UpdateScore(ctx, final.ID, win(3, 2), bestOfOne, false); err != nil {
		t.Fatal(err)
	}
	if err := f.matchRepo.UpdateScore(ctx, semi.ID, win(5, 11), bestOfOne, false); !errors.Is(err, event.ErrNextMatchStarted) {
		t.Errorf("UpdateScore: want ErrNextMatchStarted, got %v", err)
	}
	if err := f.matchRepo.ResetMatch(ctx, semi.ID); !errors.Is(err, event.ErrNextMatchStarted) {
		t.Errorf("ResetMatch: want ErrNextMatchStarted, got %v", err)
	}
	if err := f.matchRepo.DoubleForfeit(ctx, semi.ID); !errors.Is(err, event.ErrNextMatchStarted) {
		t.Errorf("DoubleForfeit: want ErrNextMatchStarted, got %v", err)
	}
	// Same winner, corrected score is fine.
	if err := f.matchRepo.UpdateScore(ctx, semi.ID, win(11, 7), bestOfOne, false); err != nil {
		t.Errorf("same-winner rescore: %v", err)
	}
	// The final not started: reset of the (now frozen) semi stays blocked, but a
	// reset of the final itself is unaffected.
	if err := f.matchRepo.ResetMatch(ctx, final.ID); err != nil {
		t.Errorf("reset final: %v", err)
	}
	if err := f.matchRepo.ResetMatch(ctx, semi.ID); err != nil {
		t.Errorf("reset semi after final reset: %v", err)
	}
}

func TestMatchRepository_CreateSubMatchesConcurrentIsIdempotent(t *testing.T) {
	f := newMatchTestFixture(t)
	ctx := context.Background()
	parent := f.newMatch(t, "final")
	parent.MatchType = "teams"
	if err := f.matchRepo.Save(ctx, parent); err != nil {
		t.Fatal(err)
	}
	cmd := event.CreateSubMatchesCommand{
		ParentMatchID: parent.ID, EventID: f.tournament.ID, Stage: "final", TeamFormat: "olympic",
		TeamAPlayers: []string{f.players[0].ID}, TeamBPlayers: []string{f.players[2].ID},
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = f.matchRepo.CreateSubMatches(ctx, cmd) }()
	}
	wg.Wait()
	if subs, _ := f.matchRepo.GetSubMatches(ctx, parent.ID); len(subs) != 5 {
		t.Errorf("want exactly 5 rubbers, got %d", len(subs))
	}
}
