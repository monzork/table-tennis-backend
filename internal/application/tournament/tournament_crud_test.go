package tournament_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"table-tennis-backend/internal/application/tournament"
	divisionDomain "table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	eventDomain "table-tennis-backend/internal/domain/tournament"
)

func TestCreateEventUseCase_Execute(t *testing.T) {
	eventRepo := newMockEventRepo()
	subTourneyRepo := newMockSubTourneyRepo()
	playerRepo := newMockPlayerRepo()
	divRepo := newMockDivisionRepo()

	uc := tournament.NewCreateEventUseCase(eventRepo, subTourneyRepo, playerRepo, divRepo)
	ctx := context.Background()

	p1 := &playerDomain.Player{ID: "p1", Gender: "M", SinglesElo: 1000, DoublesElo: 1100}
	p2 := &playerDomain.Player{ID: "p2", Gender: "F", SinglesElo: 1500, DoublesElo: 1600}
	playerRepo.players["p1"] = p1
	playerRepo.players["p2"] = p2

	div1, _ := divisionDomain.NewDivision("d1", "Div 1", 1, 1200, nil, "singles", "#000")
	div2, _ := divisionDomain.NewDivision("d2", "Div 2", 1, 2000, nil, "singles", "#fff")
	divRepo.divisions["d1"] = div1
	divRepo.divisions["d2"] = div2

	// Test valid
	res, err := uc.Execute(
		ctx,
		"Test Event",
		[]string{"d1", "d2"},
		false,
		"2026-10-01",
		"2026-10-02",
		tournament.CategoryConfig{Auto: true, Format: "single", PlayerIDs: []string{"p1"}},
		tournament.CategoryConfig{Auto: true, Format: "single", PlayerIDs: []string{"p2"}},
		tournament.CategoryConfig{Auto: true, Format: "doubles", PlayerIDs: []string{"p1", "p2"}},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{Auto: true, Format: "doubles", PlayerIDs: []string{"p1", "p2"}}, // mixed
		tournament.CategoryConfig{Auto: true, Format: "teams", PlayerIDs: []string{"p1"}},
		tournament.CategoryConfig{Auto: true, Format: "teams", PlayerIDs: []string{"p2"}},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{Auto: true, Format: "single", PlayerIDs: []string{"p1", "p2"}}, // open singles
		[]tournament.CustomEventConfig{
			{Name: "Group A", Format: "elimination", PlayerIDs: []string{"p1", "p2"}},
		},
		[]string{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res == nil {
		t.Fatalf("result is nil")
	}

	// Test errors
	_, err = uc.Execute(ctx, "Test", []string{"invalid_div"}, false, "2026-10-01", "2026-10-02", tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, nil, nil)
	if err == nil {
		t.Errorf("expected error for invalid div")
	}

	_, err = uc.Execute(ctx, "Test", nil, true, "bad-date", "2026-10-02", tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, nil, nil)
	if err == nil {
		t.Errorf("expected error for bad start date")
	}

	_, err = uc.Execute(ctx, "Test", nil, true, "2026-10-01", "bad-date", tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, nil, nil)
	if err == nil {
		t.Errorf("expected error for bad end date")
	}

	// NewEvent validation error (empty name) with a non-skip-elo division set.
	_, err = uc.Execute(ctx, "", []string{"d1"}, false, "2026-10-01", "2026-10-02", tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, tournament.CategoryConfig{}, nil, nil)
	if err == nil {
		t.Errorf("expected error for empty event name")
	}

	// Unknown player ID should be skipped (not resolvable from the cache) and
	// existingTournamentIDs containing both a real and a blank entry should
	// still succeed, exercising UpdateEventIDBulk.
	res2, err := uc.Execute(
		ctx,
		"Test Event 2",
		[]string{"d1", "d2"},
		false,
		"2026-10-01",
		"2026-10-02",
		tournament.CategoryConfig{Auto: true, Format: "single", PlayerIDs: []string{"p1", "p_unknown"}},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		nil,
		[]string{"existing1", ""},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res2 == nil {
		t.Fatalf("result is nil")
	}

	// skipElo=true (no divisions loaded) exercises the "flat" sub-tournament
	// branch and its M/F/mixed catArg mapping.
	res3, err := uc.Execute(
		ctx,
		"Test Event 3",
		nil,
		true,
		"2026-10-01",
		"2026-10-02",
		tournament.CategoryConfig{Auto: true, Format: "single", PlayerIDs: []string{"p1"}},
		tournament.CategoryConfig{Auto: true, Format: "single", PlayerIDs: []string{"p2"}},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{Auto: true, Format: "doubles", PlayerIDs: []string{"p1", "p2"}}, // mixed
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res3 == nil {
		t.Fatalf("result is nil")
	}
	for _, ev := range res3.Events {
		if !ev.SkipDivisionSplit {
			t.Errorf("expected event %q created via the flat (no-division) branch to have SkipDivisionSplit=true", ev.Name)
		}
	}
}

func TestCreateEventUseCase_Execute_TeamsMixed(t *testing.T) {
	eventRepo := newMockEventRepo()
	subTourneyRepo := newMockSubTourneyRepo()
	playerRepo := newMockPlayerRepo()
	divRepo := newMockDivisionRepo()

	uc := tournament.NewCreateEventUseCase(eventRepo, subTourneyRepo, playerRepo, divRepo)
	ctx := context.Background()

	pMale := &playerDomain.Player{ID: "pm", Gender: "M", SinglesElo: 1000}
	pFemale := &playerDomain.Player{ID: "pf", Gender: "F", SinglesElo: 1000}
	playerRepo.players["pm"] = pMale
	playerRepo.players["pf"] = pFemale

	res, err := uc.Execute(
		ctx,
		"Mixed Teams Tournament",
		nil,
		true,
		"2026-10-01",
		"2026-10-02",
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{Auto: true, Format: "round_robin", PlayerIDs: []string{"pm", "pf"}}, // teamsMixed
		tournament.CategoryConfig{},
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Events) != 1 {
		t.Fatalf("expected exactly 1 sub-event for mixed teams, got %d: %+v", len(res.Events), res.Events)
	}
	ev := res.Events[0]
	if ev.EventCategory != "open" {
		t.Errorf("expected mixed teams event category 'open' (no gender restriction), got %q", ev.EventCategory)
	}
	if len(ev.Participants) != 2 {
		t.Errorf("expected both genders admitted into the mixed teams event, got %d participants", len(ev.Participants))
	}
}

func TestCreateEventUseCase_Execute_GenderDivisions(t *testing.T) {
	eventRepo := newMockEventRepo()
	subTourneyRepo := newMockSubTourneyRepo()
	playerRepo := newMockPlayerRepo()
	divRepo := newMockDivisionRepo()

	uc := tournament.NewCreateEventUseCase(eventRepo, subTourneyRepo, playerRepo, divRepo)
	ctx := context.Background()

	// A man just above the male 1st-division threshold and a woman just
	// above the (much lower) female 1st-division threshold -- if gender
	// isn't checked when grouping by division, the man's Elo would also
	// satisfy the female band's numeric range, and vice versa is possible
	// too depending on the bands, so this must not leak across categories.
	pMale := &playerDomain.Player{ID: "pm", Gender: "M", SinglesElo: 2100}
	pFemale := &playerDomain.Player{ID: "pf", Gender: "F", SinglesElo: 1400}
	playerRepo.players["pm"] = pMale
	playerRepo.players["pf"] = pFemale

	divMale := &divisionDomain.Division{ID: "div-first-male", Name: "1st Division (Men)", DisplayOrder: 10, MinElo: 2000, MaxElo: nil, Category: "both", Gender: "M", Color: "#000"}
	divFemale := &divisionDomain.Division{ID: "div-first-female", Name: "1st Division (Women)", DisplayOrder: 12, MinElo: 1300, MaxElo: nil, Category: "both", Gender: "F", Color: "#000"}
	divRepo.divisions["div-first-male"] = divMale
	divRepo.divisions["div-first-female"] = divFemale

	res, err := uc.Execute(
		ctx,
		"Gendered Tournament",
		[]string{"div-first-male", "div-first-female"},
		false,
		"2026-10-01",
		"2026-10-02",
		tournament.CategoryConfig{Auto: true, Format: "single", PlayerIDs: []string{"pm"}},
		tournament.CategoryConfig{Auto: true, Format: "single", PlayerIDs: []string{"pf"}},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Events) != 2 {
		t.Fatalf("expected exactly 2 sub-events (one per gender), got %d: %+v", len(res.Events), res.Events)
	}

	for _, ev := range res.Events {
		if !ev.UseGenderDivisions {
			t.Errorf("expected sub-event %q created from a gender-specific division to have UseGenderDivisions=true", ev.Name)
		}
		switch ev.EventCategory {
		case "men":
			if len(ev.Participants) != 1 || ev.Participants[0].ID != "pm" {
				t.Errorf("expected men's sub-event to contain only the male player, got %+v", ev.Participants)
			}
		case "women":
			if len(ev.Participants) != 1 || ev.Participants[0].ID != "pf" {
				t.Errorf("expected women's sub-event to contain only the female player, got %+v", ev.Participants)
			}
		default:
			t.Errorf("unexpected event category %q for event %q", ev.EventCategory, ev.Name)
		}
	}
}

func TestCreateEventUseCase_Execute_ZeroPlayerCategoryStillCreatesEvent(t *testing.T) {
	eventRepo := newMockEventRepo()
	subTourneyRepo := newMockSubTourneyRepo()
	playerRepo := newMockPlayerRepo()
	divRepo := newMockDivisionRepo()

	uc := tournament.NewCreateEventUseCase(eventRepo, subTourneyRepo, playerRepo, divRepo)
	ctx := context.Background()

	div1, _ := divisionDomain.NewDivision("d1", "Div 1", 1, 1200, nil, "singles", "#000")
	divRepo.divisions["d1"] = div1

	// singlesMen is enabled but has no player IDs at all -- this used to be
	// silently skipped, leaving no event to add players to later.
	res, err := uc.Execute(
		ctx,
		"Empty Category Tournament",
		[]string{"d1"},
		false,
		"2026-10-01",
		"2026-10-02",
		tournament.CategoryConfig{Auto: true, Format: "elimination", PlayerIDs: nil},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		[]tournament.CustomEventConfig{
			{Name: "Wildcard Bracket", Format: "elimination", PlayerIDs: nil},
		},
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(res.Events) != 2 {
		t.Fatalf("expected 2 events (empty Men's Singles + empty custom event), got %d: %+v", len(res.Events), res.Events)
	}
	for _, ev := range res.Events {
		if len(ev.Participants) != 0 {
			t.Errorf("expected event %q to start with 0 participants, got %d", ev.Name, len(ev.Participants))
		}
	}
}

func TestCreateEventUseCase_Execute_AgeCategories(t *testing.T) {
	eventRepo := newMockEventRepo()
	subTourneyRepo := newMockSubTourneyRepo()
	playerRepo := newMockPlayerRepo()
	divRepo := newMockDivisionRepo()

	uc := tournament.NewCreateEventUseCase(eventRepo, subTourneyRepo, playerRepo, divRepo)
	ctx := context.Background()

	adult := &playerDomain.Player{ID: "p1", Gender: "M", SinglesElo: 1000, Birthdate: time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC)}
	young := &playerDomain.Player{ID: "p2", Gender: "M", SinglesElo: 900, Birthdate: time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC)}
	playerRepo.players["p1"] = adult
	playerRepo.players["p2"] = young

	// skipElo=true keeps this to the "flat" (no division-split) branch, so
	// each age tier produces exactly one child event.
	res, err := uc.Execute(
		ctx,
		"Youth Tournament",
		nil,
		true,
		"2026-06-01",
		"2026-06-02",
		tournament.CategoryConfig{Auto: true, Format: "elimination", PlayerIDs: []string{"p1", "p2"}, AgeCategories: []string{"u13"}},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		tournament.CategoryConfig{},
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(res.Events) != 2 {
		t.Fatalf("expected 2 events (Open Men's Singles + U13 Men's Singles), got %d: %+v", len(res.Events), res.Events)
	}

	var openEvent, u13Event *event.Event
	for _, ev := range res.Events {
		switch ev.AgeCategory {
		case "open":
			openEvent = ev
		case "u13":
			u13Event = ev
		}
	}
	if openEvent == nil || u13Event == nil {
		t.Fatalf("expected one open and one u13 event, got %+v", res.Events)
	}

	if !strings.Contains(u13Event.Name, "(U13)") {
		t.Errorf("expected u13 event name to carry a (U13) suffix, got %q", u13Event.Name)
	}
	if strings.Contains(openEvent.Name, "(U13)") || strings.Contains(openEvent.Name, "(OPEN)") {
		t.Errorf("expected open event name to carry no age suffix, got %q", openEvent.Name)
	}

	// Play-up: the adult is eligible only for Open; the young player,
	// being U13-eligible, is eligible for both Open (play up) and U13.
	if len(openEvent.Participants) != 2 {
		t.Errorf("expected both players in the Open event, got %d", len(openEvent.Participants))
	}
	if len(u13Event.Participants) != 1 || u13Event.Participants[0].ID != "p2" {
		t.Errorf("expected only the young player in the U13 event, got %+v", u13Event.Participants)
	}
}

func TestUpdateEventUseCase_Execute(t *testing.T) {
	eventRepo := newMockEventRepo()
	uc := tournament.NewUpdateEventUseCase(eventRepo)
	ctx := context.Background()

	now := time.Now()
	e, _ := eventDomain.NewTournament("e1", "Event 1", nil, true, now, now)
	eventRepo.Save(ctx, e)

	updated, err := uc.Execute(ctx, "e1", "Updated Name", "2026-10-10", "2026-10-12", 5, map[string][]int{"t": {1}}, true, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !updated.FederationEndorsed {
		t.Errorf("expected FederationEndorsed to be set to true")
	}

	updated, err = uc.Execute(ctx, "e1", "", "", "", 0, nil, false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.FederationEndorsed {
		t.Errorf("expected FederationEndorsed to be cleared back to false")
	}

	_, err = uc.Execute(ctx, "invalid", "", "", "", 0, nil, false, false)
	if err == nil {
		t.Errorf("expected error for invalid id")
	}

	eventRepo.updateErr = errors.New("update failed")
	_, err = uc.Execute(ctx, "e1", "Another Name", "", "", 0, nil, false, false)
	if err == nil {
		t.Errorf("expected error when repo Update fails")
	}
}

func TestGetAllEventsUseCase_Execute(t *testing.T) {
	eventRepo := newMockEventRepo()
	uc := tournament.NewGetAllEventsUseCase(eventRepo)
	ctx := context.Background()

	res, err := uc.Execute(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res) != 0 {
		t.Errorf("expected 0")
	}
}

func TestGetEventByIDUseCase_Execute(t *testing.T) {
	eventRepo := newMockEventRepo()
	uc := tournament.NewGetEventByIDUseCase(eventRepo)
	ctx := context.Background()

	e, _ := eventDomain.NewTournament("e1", "Event 1", nil, true, time.Now(), time.Now())
	eventRepo.Save(ctx, e)

	res, err := uc.Execute(ctx, "e1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.ID != "e1" {
		t.Errorf("expected e1")
	}
}

func TestCreateEventUseCase_EloEventsTakeTheirPlayersFromThePool(t *testing.T) {
	players := newMockPlayerRepo()
	for id, elo := range map[string]int16{"hi": 2100, "edge": 1800, "mid": 1500} {
		players.players[id] = &playerDomain.Player{ID: id, FirstName: id, Gender: "M", SinglesElo: elo}
	}
	uc := tournament.NewCreateEventUseCase(newMockEventRepo(), newMockSubTourneyRepo(), players, newMockDivisionRepo())
	pool := []string{"hi", "edge", "mid"}
	create := func(events ...tournament.CustomEventConfig) (map[string]int, error) {
		var none tournament.CategoryConfig
		res, err := uc.Execute(context.Background(), "GP", []string{"none"}, false, "2026-12-05", "2026-12-05",
			none, none, none, none, none, none, none, none, none, events, nil)
		if err != nil {
			return nil, err
		}
		sizes := map[string]int{}
		for _, e := range res.Events {
			sizes[e.Name] = len(e.Participants)
		}
		return sizes, nil
	}
	top := tournament.CustomEventConfig{Name: "1800+", Format: "elimination", PlayerIDs: pool, Range: event.EloRange{Min: 1800}}
	rest := tournament.CustomEventConfig{Name: "Under 1800", Format: "elimination", PlayerIDs: pool, Range: event.EloRange{Max: 1799}}

	sizes, err := create(top, rest)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if sizes["GP - 1800+"] != 2 || sizes["GP - Under 1800"] != 1 {
		t.Errorf("unexpected assignment: %v", sizes)
	}

	if _, err := create(top); err == nil || !strings.Contains(err.Error(), "mid") {
		t.Errorf("a selected player no event takes must be reported, got %v", err)
	}
	top.Range.Max = 1000
	if _, err := create(top); err == nil {
		t.Error("expected a reversed range to be rejected")
	}
}
