package match_test

import (
	"context"
	"testing"

	"table-tennis-backend/internal/application/match"
	eventdomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
)

func setupProposalFixtures() (*mockMatchRepo, *mockEventRepo, *mockPlayerRepo, *playerDomain.Player, *playerDomain.Player) {
	matchRepo := newMockMatchRepo()
	eventRepo := newMockEventRepo()
	playerRepo := newMockPlayerRepo()

	accountID := "acc-1"
	p1 := &playerDomain.Player{ID: "p1", FirstName: "Ana", GuardianAccountID: &accountID}
	p2 := &playerDomain.Player{ID: "p2", FirstName: "Beto"}
	playerRepo.players["p1"] = p1
	playerRepo.players["p2"] = p2

	eventRepo.events["e1"] = &eventdomain.Event{ID: "e1", Status: "in_progress", Participants: []*playerDomain.Player{p1, p2}}

	m := &eventdomain.Match{
		ID:      "m1",
		EventID: "e1",
		Stage:   "final",
		Status:  "in_progress",
		TeamA:   []*playerDomain.Player{p1},
		TeamB:   []*playerDomain.Player{p2},
	}
	matchRepo.matches["m1"] = m

	return matchRepo, eventRepo, playerRepo, p1, p2
}

func sampleWinningSets() []eventdomain.MatchSet {
	return []eventdomain.MatchSet{
		{Number: 1, ScoreA: 11, ScoreB: 5},
		{Number: 2, ScoreA: 11, ScoreB: 7},
		{Number: 3, ScoreA: 11, ScoreB: 9},
	}
}

func TestProposeMatchScoreUseCase(t *testing.T) {
	t.Run("happy path stages the proposal", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		uc := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)

		err := uc.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		m := matchRepo.matches["m1"]
		if m.ProposedByPlayerID == nil || *m.ProposedByPlayerID != "p1" {
			t.Fatalf("expected proposal staged for p1, got %+v", m.ProposedByPlayerID)
		}
	})

	t.Run("rejects when player not owned by account", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		uc := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)

		err := uc.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-WRONG", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()})
		if err == nil {
			t.Fatal("expected ownership error")
		}
	})

	t.Run("rejects when player is not a match participant", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		accountID := "acc-2"
		outsider := &playerDomain.Player{ID: "p3", GuardianAccountID: &accountID}
		playerRepo.players["p3"] = outsider

		uc := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		err := uc.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-2", MatchID: "m1", ProposedByPlayerID: "p3", Sets: sampleWinningSets()})
		if err != match.ErrPlayerNotInMatch {
			t.Fatalf("expected ErrPlayerNotInMatch, got %v", err)
		}
	})

	t.Run("materializes a virtual (not-yet-created) match via find-or-create", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, p1, p2 := setupProposalFixtures()
		// "m2" doesn't exist in matchRepo.matches yet — simulates a
		// BuildBoardCards potential matchup with no real Match row.
		matchRepo.findOrCreateID = "m2"
		matchRepo.matches["m2"] = &eventdomain.Match{
			ID:      "m2",
			EventID: "e1",
			Stage:   "group",
			Status:  "scheduled",
			TeamA:   []*playerDomain.Player{p1},
			TeamB:   []*playerDomain.Player{p2},
		}

		uc := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		err := uc.Execute(context.Background(), match.ProposeMatchScoreCommand{
			AccountID: "acc-1", ProposedByPlayerID: "p1",
			EventID: "e1", OpponentID: "p2", Stage: "group",
			Sets: sampleWinningSets(),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		m := matchRepo.matches["m2"]
		if m.ProposedByPlayerID == nil || *m.ProposedByPlayerID != "p1" {
			t.Fatalf("expected proposal staged on the materialized match, got %+v", m.ProposedByPlayerID)
		}
	})

	t.Run("rejects a virtual match missing eventId/opponentId/stage", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		uc := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		err := uc.Execute(context.Background(), match.ProposeMatchScoreCommand{
			AccountID: "acc-1", ProposedByPlayerID: "p1", Sets: sampleWinningSets(),
		})
		if err != match.ErrMissingVirtualMatchFields {
			t.Fatalf("expected ErrMissingVirtualMatchFields, got %v", err)
		}
	})

	t.Run("propagates find-or-create errors", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		matchRepo.findOrCreateErr = context.DeadlineExceeded
		uc := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		err := uc.Execute(context.Background(), match.ProposeMatchScoreCommand{
			AccountID: "acc-1", ProposedByPlayerID: "p1",
			EventID: "e1", OpponentID: "p2", Stage: "group",
			Sets: sampleWinningSets(),
		})
		if err == nil {
			t.Fatal("expected error to propagate")
		}
	})
}

func newConfirmUC(matchRepo *mockMatchRepo, eventRepo *mockEventRepo) *match.ConfirmMatchScoreUseCase {
	updateScoreUC := match.NewUpdateMatchScoreUseCase(matchRepo, eventRepo)
	return match.NewConfirmMatchScoreUseCase(matchRepo, eventRepo, updateScoreUC)
}

func TestConfirmMatchScoreUseCase(t *testing.T) {
	t.Run("no proposal returns ErrNoScoreProposal", func(t *testing.T) {
		matchRepo, eventRepo, _, _, _ := setupProposalFixtures()
		uc := newConfirmUC(matchRepo, eventRepo)

		p2 := "p2"
		if err := uc.Execute(context.Background(), "m1", &p2, false); err != match.ErrNoScoreProposal {
			t.Fatalf("expected ErrNoScoreProposal, got %v", err)
		}
	})

	t.Run("opposing participant confirms happy path, finalizes and clears proposal", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		proposeUC := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		if err := proposeUC.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()}); err != nil {
			t.Fatalf("propose failed: %v", err)
		}

		uc := newConfirmUC(matchRepo, eventRepo)
		p2 := "p2"
		if err := uc.Execute(context.Background(), "m1", &p2, false); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		m := matchRepo.matches["m1"]
		if m.ProposedByPlayerID != nil || len(m.ProposedSets) != 0 {
			t.Errorf("expected proposal cleared after confirm, got %+v", m)
		}
		if !matchRepo.scoresUpdated {
			t.Errorf("expected UpdateScore to have been called via the existing finalize path")
		}
	})

	t.Run("proposer cannot confirm their own proposal", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		proposeUC := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		_ = proposeUC.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()})

		uc := newConfirmUC(matchRepo, eventRepo)
		p1 := "p1"
		if err := uc.Execute(context.Background(), "m1", &p1, false); err != match.ErrNotOpposingParticipant {
			t.Fatalf("expected ErrNotOpposingParticipant, got %v", err)
		}
	})

	t.Run("non-participant cannot confirm", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		proposeUC := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		_ = proposeUC.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()})

		uc := newConfirmUC(matchRepo, eventRepo)
		outsider := "p3"
		if err := uc.Execute(context.Background(), "m1", &outsider, false); err != match.ErrNotOpposingParticipant {
			t.Fatalf("expected ErrNotOpposingParticipant, got %v", err)
		}
	})

	t.Run("nil confirmedByPlayerID rejected for non-admin", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		proposeUC := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		_ = proposeUC.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()})

		uc := newConfirmUC(matchRepo, eventRepo)
		if err := uc.Execute(context.Background(), "m1", nil, false); err != match.ErrNotOpposingParticipant {
			t.Fatalf("expected ErrNotOpposingParticipant, got %v", err)
		}
	})

	t.Run("admin confirm bypasses the opposing-participant check", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		proposeUC := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		_ = proposeUC.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()})

		uc := newConfirmUC(matchRepo, eventRepo)
		if err := uc.Execute(context.Background(), "m1", nil, true); err != nil {
			t.Fatalf("unexpected error for admin confirm: %v", err)
		}
		m := matchRepo.matches["m1"]
		if m.ProposedByPlayerID != nil {
			t.Errorf("expected proposal cleared after admin confirm")
		}
	})
}

func TestRejectMatchScoreProposalUseCase(t *testing.T) {
	t.Run("no proposal returns ErrNoScoreProposal", func(t *testing.T) {
		matchRepo, _, _, _, _ := setupProposalFixtures()
		uc := match.NewRejectMatchScoreProposalUseCase(matchRepo)
		if err := uc.Execute(context.Background(), "m1", "p2"); err != match.ErrNoScoreProposal {
			t.Fatalf("expected ErrNoScoreProposal, got %v", err)
		}
	})

	t.Run("opposing participant rejects, proposal cleared, re-propose loop works", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		proposeUC := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		if err := proposeUC.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()}); err != nil {
			t.Fatalf("propose failed: %v", err)
		}

		rejectUC := match.NewRejectMatchScoreProposalUseCase(matchRepo)
		if err := rejectUC.Execute(context.Background(), "m1", "p2"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		m := matchRepo.matches["m1"]
		if m.ProposedByPlayerID != nil {
			t.Fatalf("expected proposal cleared after reject, got %+v", m.ProposedByPlayerID)
		}

		// Re-propose after rejection should work again.
		if err := proposeUC.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()}); err != nil {
			t.Fatalf("expected re-propose to succeed, got %v", err)
		}
		if matchRepo.matches["m1"].ProposedByPlayerID == nil {
			t.Fatal("expected proposal staged again after re-propose")
		}
	})

	t.Run("proposer cannot reject their own proposal", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		proposeUC := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		_ = proposeUC.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()})

		rejectUC := match.NewRejectMatchScoreProposalUseCase(matchRepo)
		if err := rejectUC.Execute(context.Background(), "m1", "p1"); err != match.ErrNotOpposingParticipant {
			t.Fatalf("expected ErrNotOpposingParticipant, got %v", err)
		}
	})

	t.Run("non-participant cannot reject", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		proposeUC := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		_ = proposeUC.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()})

		rejectUC := match.NewRejectMatchScoreProposalUseCase(matchRepo)
		if err := rejectUC.Execute(context.Background(), "m1", "p3"); err != match.ErrNotOpposingParticipant {
			t.Fatalf("expected ErrNotOpposingParticipant, got %v", err)
		}
	})
}

func TestProposeMatchScoreUseCase_ErrorPaths(t *testing.T) {
	t.Run("unknown player propagates GetById error", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		uc := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		if err := uc.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "missing", Sets: sampleWinningSets()}); err == nil {
			t.Fatal("expected error for unknown player")
		}
	})

	t.Run("unknown match propagates GetByID error", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		uc := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		if err := uc.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "missing-match", ProposedByPlayerID: "p1", Sets: sampleWinningSets()}); err == nil {
			t.Fatal("expected error for unknown match")
		}
	})

	t.Run("unknown event propagates tournamentRepo error", func(t *testing.T) {
		matchRepo, eventRepo, playerRepo, _, _ := setupProposalFixtures()
		matchRepo.matches["m1"].EventID = "no-such-event"
		uc := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
		if err := uc.Execute(context.Background(), match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()}); err == nil {
			t.Fatal("expected error for unknown event")
		}
	})
}

func TestConfirmMatchScoreUseCase_ErrorPaths(t *testing.T) {
	t.Run("unknown match propagates GetByID error", func(t *testing.T) {
		matchRepo, eventRepo, _, _, _ := setupProposalFixtures()
		uc := newConfirmUC(matchRepo, eventRepo)
		if err := uc.Execute(context.Background(), "missing-match", nil, true); err == nil {
			t.Fatal("expected error for unknown match")
		}
	})
}

func TestRejectMatchScoreProposalUseCase_ErrorPaths(t *testing.T) {
	t.Run("unknown match propagates GetByID error", func(t *testing.T) {
		matchRepo, _, _, _, _ := setupProposalFixtures()
		uc := match.NewRejectMatchScoreProposalUseCase(matchRepo)
		if err := uc.Execute(context.Background(), "missing-match", "p2"); err == nil {
			t.Fatal("expected error for unknown match")
		}
	})
}

func TestProposeMatchScore_Guards(t *testing.T) {
	ctx := context.Background()
	propose := func(matchRepo *mockMatchRepo, eventRepo *mockEventRepo, playerRepo *mockPlayerRepo, cmd match.ProposeMatchScoreCommand) error {
		cmd.AccountID, cmd.ProposedByPlayerID = "acc-1", "p1"
		return match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo).Execute(ctx, cmd)
	}

	t.Run("finished match", func(t *testing.T) {
		mr, er, pr, _, _ := setupProposalFixtures()
		mr.matches["m1"].Status = eventdomain.StatusFinished
		if err := propose(mr, er, pr, match.ProposeMatchScoreCommand{MatchID: "m1", Sets: sampleWinningSets()}); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("finished event", func(t *testing.T) {
		mr, er, pr, _, _ := setupProposalFixtures()
		er.events["e1"].Status = eventdomain.StatusFinished
		if err := propose(mr, er, pr, match.ProposeMatchScoreCommand{MatchID: "m1", Sets: sampleWinningSets()}); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("impossible sets", func(t *testing.T) {
		mr, er, pr, _, _ := setupProposalFixtures()
		bad := []eventdomain.MatchSet{{ScoreA: 30, ScoreB: 5}, {ScoreA: 11, ScoreB: 5}, {ScoreA: 11, ScoreB: 5}}
		if err := propose(mr, er, pr, match.ProposeMatchScoreCommand{MatchID: "m1", Sets: bad}); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("invented final between two players is rejected", func(t *testing.T) {
		mr, er, pr, _, _ := setupProposalFixtures()
		delete(mr.matches, "m1")
		err := propose(mr, er, pr, match.ProposeMatchScoreCommand{EventID: "e1", OpponentID: "p2", Stage: "final", Sets: sampleWinningSets()})
		if err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("existing knockout match is allowed", func(t *testing.T) {
		mr, er, pr, _, _ := setupProposalFixtures()
		mr.findOrCreateID = "m1"
		if err := propose(mr, er, pr, match.ProposeMatchScoreCommand{EventID: "e1", OpponentID: "p2", Stage: "final", Sets: sampleWinningSets()}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("group match needs both players entered, and an open event", func(t *testing.T) {
		mr, er, pr, _, _ := setupProposalFixtures()
		er.events["e1"].Participants = er.events["e1"].Participants[:1]
		if err := propose(mr, er, pr, match.ProposeMatchScoreCommand{EventID: "e1", OpponentID: "p2", Stage: "group", Sets: sampleWinningSets()}); err == nil {
			t.Fatal("expected error for a non-entrant")
		}
		er.events["e1"].Status = eventdomain.StatusFinished
		if err := propose(mr, er, pr, match.ProposeMatchScoreCommand{EventID: "e1", OpponentID: "p2", Stage: "group", Sets: sampleWinningSets()}); err == nil {
			t.Fatal("expected error for a finished event")
		}
	})
	t.Run("playing yourself", func(t *testing.T) {
		mr, er, pr, _, _ := setupProposalFixtures()
		if err := propose(mr, er, pr, match.ProposeMatchScoreCommand{EventID: "e1", OpponentID: "p1", Stage: "group", Sets: sampleWinningSets()}); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestConfirmMatchScore_Guards(t *testing.T) {
	ctx := context.Background()
	staged := func() (*mockMatchRepo, *mockEventRepo) {
		mr, er, pr, _, _ := setupProposalFixtures()
		if err := match.NewProposeMatchScoreUseCase(mr, er, pr).Execute(ctx, match.ProposeMatchScoreCommand{AccountID: "acc-1", MatchID: "m1", ProposedByPlayerID: "p1", Sets: sampleWinningSets()}); err != nil {
			t.Fatal(err)
		}
		return mr, er
	}
	p2 := "p2"

	t.Run("does not overwrite a result an admin recorded", func(t *testing.T) {
		mr, er := staged()
		mr.matches["m1"].Status = eventdomain.StatusFinished
		if err := newConfirmUC(mr, er).Execute(ctx, "m1", &p2, false); err == nil {
			t.Fatal("expected error")
		}
		if mr.scoresUpdated {
			t.Error("a finished match must not be rescored")
		}
	})
	t.Run("stale proposal is not applied", func(t *testing.T) {
		mr, er := staged()
		uc := newConfirmUC(mr, er)
		// The proposer swaps in a correction between the first and second read.
		reads := 0
		mr.onGetByID = func(m *eventdomain.Match) {
			if reads++; reads == 2 {
				m.ProposedSets = []eventdomain.MatchSet{{ScoreA: 11, ScoreB: 0}, {ScoreA: 11, ScoreB: 0}, {ScoreA: 11, ScoreB: 0}}
			}
		}
		if err := uc.Execute(ctx, "m1", &p2, false); err != match.ErrProposalChanged {
			t.Fatalf("got %v, want ErrProposalChanged", err)
		}
		if mr.scoresUpdated || mr.matches["m1"].ProposedByPlayerID == nil {
			t.Error("stale confirm must neither score nor clear the newer proposal")
		}
	})
	t.Run("proposal withdrawn meanwhile", func(t *testing.T) {
		mr, er := staged()
		reads := 0
		mr.onGetByID = func(m *eventdomain.Match) {
			if reads++; reads == 2 {
				m.ProposedByPlayerID = nil
			}
		}
		if err := newConfirmUC(mr, er).Execute(ctx, "m1", &p2, false); err != match.ErrProposalChanged {
			t.Fatalf("got %v", err)
		}
	})
}

func TestUpdateScore_RejectsImpossibleSets(t *testing.T) {
	mr, er, _, _, _ := setupProposalFixtures()
	uc := match.NewUpdateMatchScoreUseCase(mr, er)
	for name, raw := range map[string][]string{
		"overshoot":        {"30-5", "11-5", "11-5"},
		"after the clinch": {"11-1", "11-1", "11-1", "11-1"},
		"negative":         {"-1-11"},
		"not numbers":      {"a-b"},
	} {
		if err := uc.Execute(context.Background(), "m1", raw, "e1", "final", false); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if mr.scoresUpdated {
		t.Error("nothing invalid may be stored")
	}
	if err := uc.Execute(context.Background(), "m1", []string{"11-5", "11-7", "11-9"}, "e1", "final", false); err != nil {
		t.Errorf("valid score rejected: %v", err)
	}
}
