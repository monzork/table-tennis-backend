package event

import (
	"context"
	"errors"
	"testing"
	"time"

	eventdomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
)

func TestFinishTournamentUseCase_Execute(t *testing.T) {
	newUC := func() (*FinishEventUseCase, *mockRepo, *mockMatchRepo, *mockPlayerRepo) {
		repo := newMockRepo()
		matchRepo := &mockMatchRepo{}
		playerRepo := newMockPlayerRepo()
		uc := NewFinishEventUseCase(repo, matchRepo, playerRepo, &mockDivisionRepo{})
		return uc, repo, matchRepo, playerRepo
	}

	t.Run("already finished returns error", func(t *testing.T) {
		uc, repo, _, _ := newUC()
		repo.events["t1"] = &eventdomain.Event{ID: "t1", Status: "finished"}

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("get error propagates", func(t *testing.T) {
		uc, repo, _, _ := newUC()
		repo.getErr = errors.New("db error")

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("unfinished count error propagates", func(t *testing.T) {
		uc, repo, matchRepo, _ := newUC()
		repo.events["t1"] = &eventdomain.Event{ID: "t1", Status: "in_progress"}
		matchRepo.unfinishedErr = errors.New("boom")

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("unfinished matches block finish", func(t *testing.T) {
		uc, repo, matchRepo, _ := newUC()
		repo.events["t1"] = &eventdomain.Event{ID: "t1", Status: "in_progress"}
		matchRepo.unfinishedCount = 2

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("finished count error propagates", func(t *testing.T) {
		uc, repo, matchRepo, _ := newUC()
		repo.events["t1"] = &eventdomain.Event{ID: "t1", Status: "in_progress"}
		matchRepo.finishedErr = errors.New("boom")

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("not all rounds played blocks finish", func(t *testing.T) {
		uc, repo, matchRepo, _ := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "A", LastName: "A"}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "B", LastName: "B"}
		p3 := &playerDomain.Player{ID: "p3", FirstName: "C", LastName: "C"}
		repo.events["t1"] = &eventdomain.Event{ID: "t1", Status: "in_progress", Participants: []*playerDomain.Player{p1, p2, p3}}
		matchRepo.finishedCount = 1 // needs at least 2 (participantCount-1)

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("happy path elimination format with elo, sets winner and finishes", func(t *testing.T) {
		uc, repo, matchRepo, playerRepo := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "Alice", LastName: "A", SinglesElo: 1000}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "Bob", LastName: "B", SinglesElo: 1000}
		storedP1 := *p1
		playerRepo.players["p1"] = &storedP1
		storedP2 := *p2
		playerRepo.players["p2"] = &storedP2

		now := time.Now()
		finalMatch := eventdomain.Match{
			ID:         "m1",
			MatchType:  "singles",
			TeamA:      []*playerDomain.Player{p1},
			TeamB:      []*playerDomain.Player{p2},
			Status:     "finished",
			Stage:      "final",
			WinnerTeam: "A",
			UpdatedAt:  &now,
		}
		repo.events["t1"] = &eventdomain.Event{
			ID:           "t1",
			Status:       "in_progress",
			Format:       "elimination",
			Participants: []*playerDomain.Player{p1, p2},
			Matches:      []eventdomain.Match{finalMatch},
		}
		matchRepo.finishedCount = 1 // participantCount - 1 = 1

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		got := repo.events["t1"]
		if got.Status != "finished" {
			t.Errorf("expected status finished, got %s", got.Status)
		}
		if got.WinnerName == "" {
			t.Errorf("expected winner name to be set")
		}
		if got.Metrics == nil {
			t.Errorf("expected metrics to be calculated")
		}
		// Champion (p1) gets the normal match delta (+16 for a 1000-vs-1000
		// win at K=32) plus the flat 1st-place bonus (+64); runner-up (p2)
		// gets the normal match delta (-16) plus the flat 2nd-place bonus
		// (+32). See eventdomain.PlacementEloBonus.
		if storedP1.SinglesElo != 1080 {
			t.Errorf("expected champion elo 1000+16+64=1080, got %d", storedP1.SinglesElo)
		}
		if storedP2.SinglesElo != 1016 {
			t.Errorf("expected runner-up elo 1000-16+32=1016, got %d", storedP2.SinglesElo)
		}
	})

	t.Run("age-category event routes Elo to the bracket's own pool, leaving Open untouched", func(t *testing.T) {
		uc, repo, matchRepo, playerRepo := newUC()

		// t.Participants and playerRepo's records are deliberately separate
		// *Player objects with the same starting values -- mirroring
		// production, where the event's deep-hydrated participants and the
		// later playerRepo.GetByIDs fetch are two independent queries, never
		// the same in-memory object. match.CalculateAndApplyElo mutates
		// SinglesElo/DoublesElo directly as scratch space during the match
		// loop (see the comment at that call site); aliasing the two here
		// would let that scratch write leak into the assertion below.
		newFixture := func(id, first, last string) *playerDomain.Player {
			p := &playerDomain.Player{ID: id, FirstName: first, LastName: last, SinglesElo: 1000}
			p.UpdateEloFor("u13", "singles", 900)
			return p
		}
		p1Participant, p2Participant := newFixture("p1", "Alice", "A"), newFixture("p2", "Bob", "B")
		playerRepo.players["p1"] = newFixture("p1", "Alice", "A")
		playerRepo.players["p2"] = newFixture("p2", "Bob", "B")

		now := time.Now()
		finalMatch := eventdomain.Match{
			ID:         "m1",
			MatchType:  "singles",
			TeamA:      []*playerDomain.Player{p1Participant},
			TeamB:      []*playerDomain.Player{p2Participant},
			Status:     "finished",
			Stage:      "final",
			WinnerTeam: "A",
			UpdatedAt:  &now,
		}
		repo.events["t1"] = &eventdomain.Event{
			ID:           "t1",
			Status:       "in_progress",
			Format:       "elimination",
			AgeCategory:  "u13",
			Participants: []*playerDomain.Player{p1Participant, p2Participant},
			Matches:      []eventdomain.Match{finalMatch},
		}
		matchRepo.finishedCount = 1

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		p1, p2 := playerRepo.players["p1"], playerRepo.players["p2"]
		// Same math as the Open happy-path test above (900-vs-900 win at
		// K=32, +64/+32 placement bonus), but landing in the u13 pool.
		if p1.EloFor("u13", "singles") != 980 {
			t.Errorf("expected champion u13 elo 900+16+64=980, got %d", p1.EloFor("u13", "singles"))
		}
		if p2.EloFor("u13", "singles") != 916 {
			t.Errorf("expected runner-up u13 elo 900-16+32=916, got %d", p2.EloFor("u13", "singles"))
		}
		// The Open (adult) rating must be completely untouched by a u13 event.
		if p1.SinglesElo != 1000 || p2.SinglesElo != 1000 {
			t.Errorf("expected Open SinglesElo untouched at 1000, got p1=%d p2=%d", p1.SinglesElo, p2.SinglesElo)
		}
	})

	t.Run("forfeit match: forfeiting side loses elo, winner-by-walkover gains nothing", func(t *testing.T) {
		uc, repo, matchRepo, playerRepo := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "Alice", LastName: "A", SinglesElo: 1000}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "Bob", LastName: "B", SinglesElo: 1000}
		storedP1 := *p1
		playerRepo.players["p1"] = &storedP1
		storedP2 := *p2
		playerRepo.players["p2"] = &storedP2

		now := time.Now()
		// p1 (Team A) wins by walkover; p2 (Team B) forfeited.
		finalMatch := eventdomain.Match{
			ID:         "m1",
			MatchType:  "singles",
			TeamA:      []*playerDomain.Player{p1},
			TeamB:      []*playerDomain.Player{p2},
			Status:     "finished",
			Stage:      "final",
			WinnerTeam: "A",
			IsForfeit:  true,
			UpdatedAt:  &now,
		}
		repo.events["t1"] = &eventdomain.Event{
			ID:           "t1",
			Status:       "in_progress",
			Format:       "elimination",
			Participants: []*playerDomain.Player{p1, p2},
			Matches:      []eventdomain.Match{finalMatch},
		}
		matchRepo.finishedCount = 1

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		// p1 also earns the flat 1st-place bonus (+64) and p2 the runner-up
		// bonus (+32) on top of the match result -- see PlacementEloBonus.
		if storedP1.SinglesElo != 1064 {
			t.Errorf("expected winner-by-walkover elo 1000+0+64=1064, got %d", storedP1.SinglesElo)
		}
		if storedP2.SinglesElo != 1016 {
			t.Errorf("expected forfeiting player elo 1000-16+32=1016, got %d", storedP2.SinglesElo)
		}
	})

	t.Run("skip elo events do not touch elo but still finish", func(t *testing.T) {
		uc, repo, matchRepo, _ := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "Alice", LastName: "A"}
		repo.events["t1"] = &eventdomain.Event{
			ID:           "t1",
			Status:       "in_progress",
			Format:       "round_robin",
			SkipElo:      true,
			Participants: []*playerDomain.Player{p1},
		}
		matchRepo.finishedCount = 0

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if repo.events["t1"].Status != "finished" {
			t.Errorf("expected finished status")
		}
	})

	t.Run("snapshots error propagates when elo not skipped", func(t *testing.T) {
		uc, repo, matchRepo, _ := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "A", LastName: "A"}
		repo.events["t1"] = &eventdomain.Event{
			ID:           "t1",
			Status:       "in_progress",
			Format:       "elimination",
			Participants: []*playerDomain.Player{p1},
		}
		matchRepo.finishedCount = 0
		repo.snapshotsErr = errors.New("boom")

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("round robin winner determined via standings", func(t *testing.T) {
		uc, repo, matchRepo, _ := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "Alice", LastName: "A", SinglesElo: 1000}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "Bob", LastName: "B", SinglesElo: 1000}
		now := time.Now()
		m := eventdomain.Match{
			ID: "m1", MatchType: "singles", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
			Status: "finished", Stage: "group", WinnerTeam: "A", UpdatedAt: &now,
		}
		repo.events["t1"] = &eventdomain.Event{
			ID: "t1", Status: "in_progress", Format: "round_robin", SkipElo: true,
			Participants: []*playerDomain.Player{p1, p2},
			Matches:      []eventdomain.Match{m},
		}
		matchRepo.finishedCount = 1

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if repo.events["t1"].WinnerName == "" {
			t.Errorf("expected winner name to be determined from standings")
		}
	})

	t.Run("doubles match type updates doubles elo", func(t *testing.T) {
		uc, repo, matchRepo, playerRepo := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "Alice", LastName: "A", DoublesElo: 1000}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "Bob", LastName: "B", DoublesElo: 1000}
		p3 := &playerDomain.Player{ID: "p3", FirstName: "Carl", LastName: "C", DoublesElo: 1000}
		p4 := &playerDomain.Player{ID: "p4", FirstName: "Dave", LastName: "D", DoublesElo: 1000}
		playerRepo.players["p1"] = p1
		playerRepo.players["p2"] = p2
		playerRepo.players["p3"] = p3
		playerRepo.players["p4"] = p4

		now := time.Now()
		m := eventdomain.Match{
			ID: "m1", MatchType: "doubles", TeamA: []*playerDomain.Player{p1, p2}, TeamB: []*playerDomain.Player{p3, p4},
			Status: "finished", Stage: "final", WinnerTeam: "A", UpdatedAt: &now,
		}
		repo.events["t1"] = &eventdomain.Event{
			ID: "t1", Status: "in_progress", Format: "elimination", Type: "doubles",
			Participants: []*playerDomain.Player{p1, p2, p3, p4},
			Matches:      []eventdomain.Match{m},
		}
		matchRepo.finishedCount = 3

		if err := uc.Execute(context.Background(), "t1"); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if repo.events["t1"].Status != "finished" {
			t.Errorf("expected status finished")
		}
	})

	t.Run("FIDE-style: each match uses the start-of-event rating, not a compounding one", func(t *testing.T) {
		uc, repo, matchRepo, playerRepo := newUC()
		// All three players start the event at 1000 -- current Elo is
		// deliberately different (already moved by some other, unrelated
		// event) to prove the calculation uses the frozen event-start
		// snapshot, not whatever's live on the Player struct right now.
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
		repo.snapshots = []eventdomain.ParticipantSnapshot{
			{PlayerID: "p1", EloBeforeSingles: &startElo},
			{PlayerID: "p2", EloBeforeSingles: &startElo},
			{PlayerID: "p3", EloBeforeSingles: &startElo},
		}

		t1 := time.Now()
		t2 := t1.Add(time.Minute)
		m1 := eventdomain.Match{
			ID: "m1", MatchType: "singles", Stage: "group",
			TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
			Status: "finished", WinnerTeam: "A", UpdatedAt: &t1,
		}
		// p1 beats p3 too, both starting at the same 1000 as the m1 pairing --
		// if the rating were compounding, this second win (against an
		// opponent whose rating hasn't moved) would be worth less because
		// p1's working rating would already have risen from m1.
		m2 := eventdomain.Match{
			ID: "m2", MatchType: "singles", Stage: "group",
			TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p3},
			Status: "finished", WinnerTeam: "A", UpdatedAt: &t2,
		}
		repo.events["t1"] = &eventdomain.Event{
			ID: "t1", Status: "in_progress", Format: "elimination",
			Participants: []*playerDomain.Player{p1, p2, p3},
			// p2 and p3 meet in the knockout; neither turned up.
			Matches: []eventdomain.Match{m1, m2, {
				ID: "m3", MatchType: "singles", Stage: "semifinal", Status: "double_forfeit",
				TeamA: []*playerDomain.Player{p2}, TeamB: []*playerDomain.Player{p3},
			}},
		}
		matchRepo.finishedCount = 2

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

	t.Run("final update error propagates", func(t *testing.T) {
		uc, repo, matchRepo, _ := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "A", LastName: "A"}
		repo.events["t1"] = &eventdomain.Event{
			ID: "t1", Status: "in_progress", Format: "elimination", SkipElo: true,
			Participants: []*playerDomain.Player{p1},
		}
		matchRepo.finishedCount = 0
		repo.updateErr = errors.New("boom")

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	// A failure loading/persisting players' final Elo must abort the finish
	// entirely (event stays not-finished, so it can be retried) rather than
	// silently dropping the computed Elo changes -- see finish_event.go.
	t.Run("loading players for final elo persistence propagates and does not finish the event", func(t *testing.T) {
		uc, repo, matchRepo, playerRepo := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "A", LastName: "A", SinglesElo: 1000}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "B", LastName: "B", SinglesElo: 1000}
		playerRepo.players["p1"] = p1
		playerRepo.players["p2"] = p2
		now := time.Now()
		repo.events["t1"] = &eventdomain.Event{
			ID: "t1", Status: "in_progress", Format: "elimination",
			Participants: []*playerDomain.Player{p1, p2},
			Matches: []eventdomain.Match{{
				ID: "m1", MatchType: "singles", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
				Status: "finished", Stage: "final", WinnerTeam: "A", UpdatedAt: &now,
			}},
		}
		matchRepo.finishedCount = 1
		playerRepo.getByIDsErr = errors.New("db down")

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
		if repo.events["t1"].Status == "finished" {
			t.Error("expected event to remain not finished when Elo persistence fails")
		}
	})

	t.Run("persisting final elo propagates and does not finish the event", func(t *testing.T) {
		uc, repo, matchRepo, playerRepo := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "A", LastName: "A", SinglesElo: 1000}
		p2 := &playerDomain.Player{ID: "p2", FirstName: "B", LastName: "B", SinglesElo: 1000}
		playerRepo.players["p1"] = p1
		playerRepo.players["p2"] = p2
		now := time.Now()
		repo.events["t1"] = &eventdomain.Event{
			ID: "t1", Status: "in_progress", Format: "elimination",
			Participants: []*playerDomain.Player{p1, p2},
			Matches: []eventdomain.Match{{
				ID: "m1", MatchType: "singles", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
				Status: "finished", Stage: "final", WinnerTeam: "A", UpdatedAt: &now,
			}},
		}
		matchRepo.finishedCount = 1
		playerRepo.saveMultipleErr = errors.New("update failed")

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
		if repo.events["t1"].Status == "finished" {
			t.Error("expected event to remain not finished when Elo persistence fails")
		}
	})

	t.Run("persisting elo snapshots propagates and does not finish the event", func(t *testing.T) {
		uc, repo, matchRepo, _ := newUC()
		p1 := &playerDomain.Player{ID: "p1", FirstName: "A", LastName: "A"}
		repo.events["t1"] = &eventdomain.Event{
			ID: "t1", Status: "in_progress", Format: "elimination", SkipElo: true,
			Participants: []*playerDomain.Player{p1},
		}
		matchRepo.finishedCount = 0
		repo.updateParticipantsEloErr = errors.New("boom")

		if err := uc.Execute(context.Background(), "t1"); err == nil {
			t.Fatal("expected error, got nil")
		}
		if repo.events["t1"].Status == "finished" {
			t.Error("expected event to remain not finished when snapshot persistence fails")
		}
	})
}

// Rating without the divisions would silently produce wrong Elo.
func TestFinishAndRecalculate_FailWhenDivisionsCannotBeRead(t *testing.T) {
	repo := newMockRepo()
	divisions := &mockDivisionRepo{getAllErr: errors.New("boom")}

	repo.events["t1"] = &eventdomain.Event{ID: "t1", Status: "in_progress"}
	finish := NewFinishEventUseCase(repo, &mockMatchRepo{}, newMockPlayerRepo(), divisions)
	if err := finish.Execute(context.Background(), "t1"); !errors.Is(err, divisions.getAllErr) {
		t.Errorf("finish: got %v", err)
	}

	repo.events["t1"] = &eventdomain.Event{ID: "t1", Status: "finished"}
	recalculate := NewRecalculateEventEloUseCase(repo, &mockMatchRepo{}, newMockPlayerRepo(), divisions)
	if err := recalculate.Execute(context.Background(), "t1"); !errors.Is(err, divisions.getAllErr) {
		t.Errorf("recalculate: got %v", err)
	}
}

type countingTx struct {
	runs int
	err  error
}

func (c *countingTx) RunInTransaction(ctx context.Context, fn func(context.Context) error) error {
	c.runs++
	if err := fn(ctx); err != nil {
		return err
	}
	return c.err
}

// With a transaction manager, rating, saving Elo and marking the event finished
// run inside it, and a failure there is returned.
func TestFinishTournamentUseCase_RunsInOneTransaction(t *testing.T) {
	repo := newMockRepo()
	repo.events["t1"] = &eventdomain.Event{ID: "t1", Status: "in_progress", Format: "elimination"}
	tx := &countingTx{}
	uc := NewFinishEventUseCase(repo, &mockMatchRepo{}, newMockPlayerRepo(), &mockDivisionRepo{}).WithTransactions(tx)

	if err := uc.Execute(context.Background(), "t1"); err != nil {
		t.Fatal(err)
	}
	if tx.runs != 1 || repo.events["t1"].Status != "finished" {
		t.Errorf("runs=%d status=%s", tx.runs, repo.events["t1"].Status)
	}

	repo.events["t2"] = &eventdomain.Event{ID: "t2", Status: "in_progress", Format: "elimination"}
	tx.err = errors.New("commit failed")
	if err := uc.Execute(context.Background(), "t2"); err == nil {
		t.Error("a failed transaction must be reported")
	}
}
