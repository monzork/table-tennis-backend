package match_test

import (
	"context"
	"errors"
	"testing"

	"table-tennis-backend/internal/application/match"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

func newSubmitFixture() (*match.SubmitScoreUseCase, *mockMatchRepo, *mockEventRepo) {
	matches, events := newMockMatchRepo(), newMockEventRepo()
	events.events["e1"] = &eventdomain.Event{ID: "e1"}
	players := newMockPlayerRepo()
	create := match.NewCreateMatchUseCase(matches, players, events, newMockDivisionRepo())
	update := match.NewUpdateMatchScoreUseCase(matches, events)
	return match.NewSubmitScoreUseCase(matches, create, update), matches, events
}

func TestSubmitPublic(t *testing.T) {
	ctx := context.Background()
	uc, matches, _ := newSubmitFixture()
	matches.matches["m1"] = &eventdomain.Match{ID: "m1", EventID: "e1", Stage: "group", Status: eventdomain.StatusInProgress}
	matches.matches["done"] = &eventdomain.Match{ID: "done", EventID: "e1", Stage: "group", Status: eventdomain.StatusFinished}
	three := 3

	for _, id := range []string{"", "nil", "undefined", "missing"} {
		if _, err := uc.SubmitPublic(ctx, match.SubmitScoreCommand{MatchID: id}); !errors.Is(err, match.ErrMatchNotFound) {
			t.Errorf("id %q: got %v", id, err)
		}
	}
	if _, err := uc.SubmitPublic(ctx, match.SubmitScoreCommand{MatchID: "done"}); !errors.Is(err, match.ErrMatchClosed) {
		t.Errorf("finished: got %v", err)
	}
	if _, err := uc.SubmitPublic(ctx, match.SubmitScoreCommand{MatchID: "done", IsAdmin: true, Scores: []string{"11-5", "11-5", "11-5"}}); err != nil {
		t.Errorf("admin may change a finished match: %v", err)
	}

	res, err := uc.SubmitPublic(ctx, match.SubmitScoreCommand{MatchID: "m1", EventID: "ignored", Stage: "ignored", Scores: []string{"11-5"}, TableNumber: &three, RefereeID: "ref"})
	if err != nil || res.EventID != "e1" || res.Stage != "group" || res.Unchanged || res.After == nil {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if matches.matches["m1"].TableNumber == nil || *matches.matches["m1"].TableNumber != 3 {
		t.Error("table not stored")
	}

	matches.occupiedTables[4] = true
	four := 4
	if _, err := uc.SubmitPublic(ctx, match.SubmitScoreCommand{MatchID: "m1", TableNumber: &four}); !errors.Is(err, match.ErrTableTaken) {
		t.Errorf("occupied table: got %v", err)
	}
}

func TestSubmitPublicCreatesMatchFromSides(t *testing.T) {
	uc, matches, _ := newSubmitFixture()
	matches.matches["old"] = &eventdomain.Match{ID: "old", EventID: "e1", Stage: "group", Status: eventdomain.StatusInProgress,
		TeamA: []*player.Player{{ID: "a"}}, TeamB: []*player.Player{{ID: "b"}}}
	res, err := uc.SubmitPublic(context.Background(), match.SubmitScoreCommand{MatchID: "nil", EventID: "e1", Stage: "group", P1ID: "a", P2ID: "b", Scores: []string{"11-3"}})
	if err != nil || res.MatchID != "old" {
		t.Fatalf("an existing match is reused: res=%+v err=%v", res, err)
	}
}

func TestSubmitPublicCreateFailure(t *testing.T) {
	uc, _, _ := newSubmitFixture()
	_, err := uc.SubmitPublic(context.Background(), match.SubmitScoreCommand{MatchID: "nil", EventID: "missing", P1ID: "a", P2ID: "b"})
	var step *match.StepError
	if !errors.As(err, &step) || step.Step != match.StepCreate {
		t.Fatalf("got %v", err)
	}
}

func TestSubmitAdmin(t *testing.T) {
	ctx := context.Background()
	uc, matches, _ := newSubmitFixture()
	matches.matches["m1"] = &eventdomain.Match{ID: "m1", EventID: "e1", Stage: "group", Status: eventdomain.StatusInProgress}
	five := 5

	res, err := uc.SubmitAdmin(ctx, match.SubmitScoreCommand{MatchID: "m1", EventID: "e1", Scores: []string{"11-5"}, TableNumber: &five})
	if err != nil || res.Stage != "group" || res.PrevStatus != eventdomain.StatusInProgress || res.After == nil {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	matches.occupiedTables[5] = true
	if _, err := uc.SubmitAdmin(ctx, match.SubmitScoreCommand{MatchID: "m1", EventID: "e1", TableNumber: &five}); !errors.Is(err, match.ErrTableTaken) {
		t.Errorf("occupied table: got %v", err)
	}
	_, err = uc.SubmitAdmin(ctx, match.SubmitScoreCommand{EventID: "missing", P1ID: "a", P2ID: "b"})
	var step *match.StepError
	if !errors.As(err, &step) || step.Step != match.StepCreate {
		t.Errorf("create failure: got %v", err)
	}
}

func newSquadsFixture() (*match.UpdateSquadsUseCase, *mockMatchRepo) {
	matches, events := newMockMatchRepo(), newMockEventRepo()
	events.events["e1"] = &eventdomain.Event{ID: "e1", TeamFormat: "corbillon"}
	matches.matches["tie"] = &eventdomain.Match{ID: "tie", EventID: "e1", Stage: "group", Status: eventdomain.StatusInProgress}
	matches.matches["done"] = &eventdomain.Match{ID: "done", EventID: "e1", Status: eventdomain.StatusFinished}
	matches.matches["noevent"] = &eventdomain.Match{ID: "noevent", EventID: "gone"}
	matches.subMatches["tie"] = []*eventdomain.Match{{ID: "s1", RoundNumber: 1}}
	return match.NewUpdateSquadsUseCase(matches, events, match.NewTeamMatchOrchestratorUseCase(matches)), matches
}

func TestUpdateSquads(t *testing.T) {
	ctx := context.Background()
	uc, matches := newSquadsFixture()
	full := [4]string{"p1", "p2", "", ""}
	var step *match.StepError

	if _, err := uc.Execute(ctx, match.UpdateSquadsCommand{MatchID: "nil", Public: true}); !errors.Is(err, match.ErrMatchNotFound) {
		t.Errorf("sentinel: %v", err)
	}
	if _, err := uc.Execute(ctx, match.UpdateSquadsCommand{MatchID: "x"}); !errors.As(err, &step) || step.Step != match.StepMatch {
		t.Errorf("missing match: %v", err)
	}
	if _, err := uc.Execute(ctx, match.UpdateSquadsCommand{MatchID: "done", Public: true}); !errors.Is(err, match.ErrMatchClosed) {
		t.Errorf("closed: %v", err)
	}
	if _, err := uc.Execute(ctx, match.UpdateSquadsCommand{MatchID: "noevent"}); !errors.As(err, &step) || step.Step != match.StepEvent {
		t.Errorf("missing event: %v", err)
	}
	if _, err := uc.Execute(ctx, match.UpdateSquadsCommand{MatchID: "tie", SquadA: [4]string{"p1"}, SquadB: full}); !errors.Is(err, match.ErrSquadIncomplete) {
		t.Errorf("incomplete: %v", err)
	}
	if _, err := uc.Execute(ctx, match.UpdateSquadsCommand{MatchID: "tie", SquadA: [4]string{"p1", "00000000-0000-0000-0000-000000000000"}, SquadB: full}); !errors.Is(err, match.ErrSquadIncomplete) {
		t.Errorf("nil uuid: %v", err)
	}
	if _, err := uc.Execute(ctx, match.UpdateSquadsCommand{MatchID: "done", IsAdmin: true, Public: true, SquadA: full, SquadB: full}); !errors.As(err, &step) || step.Step != match.StepSquads {
		t.Errorf("no sub-matches: %v", err)
	}

	three := 3
	res, err := uc.Execute(ctx, match.UpdateSquadsCommand{MatchID: "tie", SquadA: full, SquadB: full, Public: true, Pin: "1234", TableNumber: &three})
	if err != nil || res.EventID != "e1" || res.Stage != "group" || !matches.squadsUpdated {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if got := matches.matches["tie"].TableNumber; got == nil || *got != 3 {
		t.Error("public form stores the table")
	}
	if _, err := uc.Execute(ctx, match.UpdateSquadsCommand{MatchID: "tie", SquadA: full, SquadB: full}); err != nil {
		t.Fatal(err)
	}
	if matches.matches["tie"].TableNumber == nil {
		t.Error("admin form leaves the table alone")
	}
}

func TestFindOrCreateCreates(t *testing.T) {
	uc, matches, _ := newSubmitFixture()
	res, err := uc.SubmitPublic(context.Background(), match.SubmitScoreCommand{MatchID: "", EventID: "e1", Stage: "group", P1ID: "a", P2ID: "b", Scores: []string{"11-3"}})
	if err != nil || matches.matches[res.MatchID] == nil {
		t.Fatalf("a missing match is created: res=%+v err=%v", res, err)
	}
}
