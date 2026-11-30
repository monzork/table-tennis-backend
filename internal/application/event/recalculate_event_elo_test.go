package event

import (
	"context"
	"errors"
	"testing"
	"time"

	tournamentDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
)

func TestRecalculateTournamentEloUseCase_Execute(t *testing.T) {
	newUC := func() (*RecalculateTournamentEloUseCase, *mockRepo, *mockPlayerRepo) {
		repo := newMockRepo()
		playerRepo := newMockPlayerRepo()
		uc := NewRecalculateTournamentEloUseCase(repo, &mockMatchRepo{}, playerRepo, &mockDivisionRepo{})
		return uc, repo, playerRepo
	}
	newUCWithMatchRepo := func() (*RecalculateTournamentEloUseCase, *mockRepo, *mockMatchRepo, *mockPlayerRepo) {
		repo := newMockRepo()
		matchRepo := &mockMatchRepo{}
		playerRepo := newMockPlayerRepo()
		uc := NewRecalculateTournamentEloUseCase(repo, matchRepo, playerRepo, &mockDivisionRepo{})
		return uc, repo, matchRepo, playerRepo
	}

	t.Run("get error propagates", func(t *testing.T) {
		uc, repo, _ := newUC()
		repo.getErr = errors.New("db error")
		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("skip elo event rejected", func(t *testing.T) {
		uc, repo, _ := newUC()
		repo.events["t1"] = &tournamentDomain.Event{ID: "t1", SkipElo: true}
		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("snapshots error propagates", func(t *testing.T) {
		uc, repo, _ := newUC()
		repo.events["t1"] = &tournamentDomain.Event{ID: "t1"}
		repo.snapshotsErr = errors.New("boom")
		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("happy path recalculates elo and updates event", func(t *testing.T) {
		uc, repo, playerRepo := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "Alice", LastName: "A", SinglesElo: 1000}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "Bob", LastName: "B", SinglesElo: 1000}
		storedP1 := *p1
		playerRepo.players["p1"] = &storedP1
		storedP2 := *p2
		playerRepo.players["p2"] = &storedP2

		now := time.Now()
		eloBefore1 := int16(1000)
		m := tournamentDomain.Match{
			ID: "m1", MatchType: "singles", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
			Status: "finished", Stage: "final", WinnerTeam: "A", UpdatedAt: &now,
		}
		repo.events["t1"] = &tournamentDomain.Event{
			ID: "t1", Format: "elimination", Participants: []*playerDomain.Player{p1, p2},
			Matches: []tournamentDomain.Match{m},
		}
		repo.snapshots = []tournamentDomain.ParticipantSnapshot{
			{PlayerID: "p1", EloBeforeSingles: &eloBefore1},
		}

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if repo.updateCalls != 1 {
			t.Errorf("expected event to be updated, got %d calls", repo.updateCalls)
		}
		if repo.events["t1"].Metrics == nil {
			t.Errorf("expected metrics recalculated")
		}
		// Champion (p1) gets the normal match delta (+16) plus the flat
		// 1st-place bonus (+64); runner-up (p2) gets the normal match delta
		// (-16) plus the flat 2nd-place bonus (+32).
		if storedP1.SinglesElo != 1080 {
			t.Errorf("expected champion elo 1000+16+64=1080, got %d", storedP1.SinglesElo)
		}
		if storedP2.SinglesElo != 1016 {
			t.Errorf("expected runner-up elo 1000-16+32=1016, got %d", storedP2.SinglesElo)
		}
	})

	t.Run("age-category event routes Elo to the bracket's own pool, leaving Open untouched", func(t *testing.T) {
		uc, repo, playerRepo := newUC()

		// Separate *Player objects for t.Participants vs playerRepo's
		// records, matching production (two independent queries) -- see the
		// identical comment in finish_event_test.go for why this matters.
		newFixture := func(id, first, last string) *playerDomain.Player {
			p := &playerDomain.Player{ID: id, FirstName: first, LastName: last, SinglesElo: 1000}
			p.UpdateEloFor("u13", "singles", 900)
			return p
		}
		p1Participant, p2Participant := newFixture("p1", "Alice", "A"), newFixture("p2", "Bob", "B")
		playerRepo.players["p1"] = newFixture("p1", "Alice", "A")
		playerRepo.players["p2"] = newFixture("p2", "Bob", "B")

		now := time.Now()
		m := tournamentDomain.Match{
			ID: "m1", MatchType: "singles", TeamA: []*playerDomain.Player{p1Participant}, TeamB: []*playerDomain.Player{p2Participant},
			Status: "finished", Stage: "final", WinnerTeam: "A", UpdatedAt: &now,
		}
		repo.events["t1"] = &tournamentDomain.Event{
			ID: "t1", Format: "elimination", AgeCategory: "u13", Participants: []*playerDomain.Player{p1Participant, p2Participant},
			Matches: []tournamentDomain.Match{m},
		}

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		p1, p2 := playerRepo.players["p1"], playerRepo.players["p2"]
		if p1.EloFor("u13", "singles") != 980 {
			t.Errorf("expected champion u13 elo 900+16+64=980, got %d", p1.EloFor("u13", "singles"))
		}
		if p2.EloFor("u13", "singles") != 916 {
			t.Errorf("expected runner-up u13 elo 900-16+32=916, got %d", p2.EloFor("u13", "singles"))
		}
		if p1.SinglesElo != 1000 || p2.SinglesElo != 1000 {
			t.Errorf("expected Open SinglesElo untouched at 1000, got p1=%d p2=%d", p1.SinglesElo, p2.SinglesElo)
		}
	})

	t.Run("final update error propagates", func(t *testing.T) {
		uc, repo, _ := newUC()
		repo.events["t1"] = &tournamentDomain.Event{ID: "t1"}
		repo.updateErr = errors.New("boom")
		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	// A failure loading/persisting players' final Elo must abort the
	// recalculation entirely rather than silently dropping the computed Elo
	// changes -- see recalculate_event_elo.go.
	t.Run("loading players for final elo persistence propagates", func(t *testing.T) {
		uc, repo, playerRepo := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "A", LastName: "A", SinglesElo: 1000}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "B", LastName: "B", SinglesElo: 1000}
		playerRepo.players["p1"] = p1
		playerRepo.players["p2"] = p2
		now := time.Now()
		repo.events["t1"] = &tournamentDomain.Event{
			ID:           "t1",
			Participants: []*playerDomain.Player{p1, p2},
			Matches: []tournamentDomain.Match{{
				ID: "m1", MatchType: "singles", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
				Status: "finished", Stage: "final", WinnerTeam: "A", UpdatedAt: &now,
			}},
		}
		playerRepo.getByIDsErr = errors.New("db down")

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("persisting final elo propagates", func(t *testing.T) {
		uc, repo, playerRepo := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "A", LastName: "A", SinglesElo: 1000}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "B", LastName: "B", SinglesElo: 1000}
		playerRepo.players["p1"] = p1
		playerRepo.players["p2"] = p2
		now := time.Now()
		repo.events["t1"] = &tournamentDomain.Event{
			ID:           "t1",
			Participants: []*playerDomain.Player{p1, p2},
			Matches: []tournamentDomain.Match{{
				ID: "m1", MatchType: "singles", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
				Status: "finished", Stage: "final", WinnerTeam: "A", UpdatedAt: &now,
			}},
		}
		playerRepo.saveMultipleErr = errors.New("update failed")

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("persisting elo snapshots propagates", func(t *testing.T) {
		uc, repo, _ := newUC()
		repo.events["t1"] = &tournamentDomain.Event{ID: "t1"}
		repo.updateParticipantsEloErr = errors.New("boom")
		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("doubles match type updates doubles elo", func(t *testing.T) {
		uc, repo, playerRepo := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "Alice", LastName: "A", DoublesElo: 1000}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "Bob", LastName: "B", DoublesElo: 1000}
		p3 := &playerDomain.Player{ID: "p3", FirstName: "Carl", LastName: "C", DoublesElo: 1000}
		p4 := &playerDomain.Player{ID: "p4", FirstName: "Dave", LastName: "D", DoublesElo: 1000}
		playerRepo.players["p1"] = p1
		playerRepo.players["p2"] = p2
		playerRepo.players["p3"] = p3
		playerRepo.players["p4"] = p4

		now := time.Now()
		m := tournamentDomain.Match{
			ID: "m1", MatchType: "doubles", TeamA: []*playerDomain.Player{p1, p2}, TeamB: []*playerDomain.Player{p3, p4},
			Status: "finished", Stage: "final", WinnerTeam: "A", UpdatedAt: &now,
		}
		repo.events["t1"] = &tournamentDomain.Event{
			ID: "t1", Type: "doubles",
			Participants: []*playerDomain.Player{p1, p2, p3, p4},
			Matches:      []tournamentDomain.Match{m},
		}

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("teams match type skipped in elo processing", func(t *testing.T) {
		uc, repo, _ := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "A", LastName: "A", SinglesElo: 1000}
		now := time.Now()
		m := tournamentDomain.Match{
			ID: "m1", MatchType: "teams", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{},
			Status: "finished", WinnerTeam: "A", UpdatedAt: &now,
		}
		repo.events["t1"] = &tournamentDomain.Event{
			ID: "t1", Participants: []*playerDomain.Player{p1},
			Matches: []tournamentDomain.Match{m},
		}

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("single forfeit: forfeiting side loses elo, winner gains nothing; double forfeit skipped entirely", func(t *testing.T) {
		uc, repo, playerRepo := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "Alice", LastName: "A", SinglesElo: 1000}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "Bob", LastName: "B", SinglesElo: 1000}
		p3 := &playerDomain.Player{ID: "p3", FirstName: "Carl", LastName: "C", SinglesElo: 1000}
		storedP1 := *p1
		playerRepo.players["p1"] = &storedP1
		storedP2 := *p2
		playerRepo.players["p2"] = &storedP2
		storedP3 := *p3
		playerRepo.players["p3"] = &storedP3

		now := time.Now()
		// p1 (Team A) is the winner-by-walkover; p2 (Team B) forfeited.
		singleForfeit := tournamentDomain.Match{
			ID: "m1", MatchType: "singles", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
			Status: "finished", WinnerTeam: "A", IsForfeit: true, UpdatedAt: &now,
		}
		doubleForfeit := tournamentDomain.Match{
			ID: "m2", MatchType: "singles", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p3},
			Status: "double_forfeit", WinnerTeam: "", UpdatedAt: &now,
		}
		repo.events["t1"] = &tournamentDomain.Event{
			ID: "t1", Participants: []*playerDomain.Player{p1, p2, p3},
			Matches: []tournamentDomain.Match{singleForfeit, doubleForfeit},
		}

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if storedP1.SinglesElo != 1000 {
			t.Errorf("expected winner-by-walkover to gain nothing, got p1=%d", storedP1.SinglesElo)
		}
		if storedP2.SinglesElo != 984 {
			t.Errorf("expected forfeiting player to lose elo like a normal loss (1000-16=984), got p2=%d", storedP2.SinglesElo)
		}
		if storedP3.SinglesElo != 1000 {
			t.Errorf("expected double-forfeit match to be skipped entirely, got p3=%d", storedP3.SinglesElo)
		}
	})

	t.Run("FIDE-style: each match uses the start-of-event rating, not a compounding one", func(t *testing.T) {
		uc, repo, matchRepo, playerRepo := newUCWithMatchRepo()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "Alice", LastName: "A", SinglesElo: 1234}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "Bob", LastName: "B", SinglesElo: 1234}
		p3 := &playerDomain.Player{ID: "p3", FirstName: "Carl", LastName: "C", SinglesElo: 1234}
		storedP1 := *p1
		playerRepo.players["p1"] = &storedP1
		storedP2 := *p2
		playerRepo.players["p2"] = &storedP2
		storedP3 := *p3
		playerRepo.players["p3"] = &storedP3

		startElo := int16(1000)
		repo.snapshots = []tournamentDomain.ParticipantSnapshot{
			{PlayerID: "p1", EloBeforeSingles: &startElo},
			{PlayerID: "p2", EloBeforeSingles: &startElo},
			{PlayerID: "p3", EloBeforeSingles: &startElo},
		}

		t1 := time.Now()
		t2 := t1.Add(time.Minute)
		m1 := tournamentDomain.Match{
			ID: "m1", MatchType: "singles", Stage: "group",
			TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
			Status: "finished", WinnerTeam: "A", UpdatedAt: &t1,
		}
		m2 := tournamentDomain.Match{
			ID: "m2", MatchType: "singles", Stage: "group",
			TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p3},
			Status: "finished", WinnerTeam: "A", UpdatedAt: &t2,
		}
		repo.events["t1"] = &tournamentDomain.Event{
			ID:           "t1",
			Participants: []*playerDomain.Player{p1, p2, p3},
			Matches:      []tournamentDomain.Match{m1, m2},
		}

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		d1 := matchRepo.eloDeltas["m1"]
		d2 := matchRepo.eloDeltas["m2"]
		if d1[0] == nil || d2[0] == nil {
			t.Fatalf("expected both matches to have a recorded Elo delta, got %+v / %+v", d1, d2)
		}
		if *d1[0] != *d2[0] {
			t.Errorf("expected identical deltas for two matches played from the same starting rating against equally-rated opponents, got m1=%v m2=%v", *d1[0], *d2[0])
		}

		wantFinal := int16(1234) + int16(*d1[0]) + int16(*d2[0]) // current rating + this event's deltas
		if storedP1.SinglesElo != wantFinal {
			t.Errorf("expected p1's final Elo to be current rating + both match deltas = %d, got %d", wantFinal, storedP1.SinglesElo)
		}
	})
}
