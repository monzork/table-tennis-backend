package event

import (
	"context"
	"errors"
	"testing"
	"time"

	subEventDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	singleTournamentDomain "table-tennis-backend/internal/domain/tournament"
)

func TestOwnAgeCategory(t *testing.T) {
	for birth, want := range map[int]string{2018: "u11", 2016: "u11", 2015: "u13", 2014: "u13", 2013: "u15", 2012: "u15", 2011: "u17", 2010: "u17", 2009: ""} {
		p := &playerDomain.Player{Birthdate: time.Date(birth, 12, 31, 0, 0, 0, 0, time.UTC)}
		if got := subEventDomain.OwnAgeCategory(p, 2026); got != want {
			t.Errorf("born %d: got %q want %q", birth, got, want)
		}
	}
}

func TestAutoEnrollUseCase(t *testing.T) {
	ctx := context.Background()
	born := func(id, gender string, year int) *playerDomain.Player {
		return &playerDomain.Player{ID: id, Gender: gender, Birthdate: time.Date(year, 5, 1, 0, 0, 0, 0, time.UTC)}
	}
	girl, boy, adult, placeholder := born("girl", "F", 2014), born("boy", "M", 2016), born("adult", "M", 1990), born("ph", "M", 2026)
	players := newMockPlayerRepo()
	for _, p := range []*playerDomain.Player{girl, boy, adult, placeholder} {
		players.players[p.ID] = p
	}
	start := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	girls := &subEventDomain.Event{ID: "g13", Type: "singles", EventCategory: "women", AgeCategory: "u13", StartDate: start}
	events := newMockRepo()
	events.events["g13"] = girls
	parents := newMockSingleTournamentRepo()
	parents.tournaments["t"] = &singleTournamentDomain.Tournament{ID: "t", StartDate: start, Events: []*subEventDomain.Event{
		{ID: "b13", Type: "singles", EventCategory: "men", AgeCategory: "u13"},
		{ID: "old", Type: "singles", EventCategory: "women", AgeCategory: "u13", Status: "finished"},
		girls,
	}}
	uc := NewAutoEnrollUseCase(parents, players, NewEnrollPlayerUseCase(events, players, nil))

	if _, e, err := uc.Execute(ctx, "t", "girl"); err != nil || e.ID != "g13" {
		t.Fatalf("girl: %v %v", e, err)
	}
	girls.Participants = []*playerDomain.Player{girl}
	for id, want := range map[string]error{"girl": ErrAlreadyEnrolled, "boy": ErrNoMatchingEvent, "adult": ErrNoYouthCategory, "ph": ErrSuspectBirthdate} {
		if _, _, err := uc.Execute(ctx, "t", id); !errors.Is(err, want) {
			t.Errorf("%s: got %v want %v", id, err, want)
		}
	}
	if _, _, err := uc.Execute(ctx, "t", "nobody"); err == nil {
		t.Error("expected unknown player error")
	}
	parents.getByIDDeepErr = errors.New("db")
	if _, _, err := uc.Execute(ctx, "t", "girl"); err == nil {
		t.Error("expected tournament error")
	}
}

func TestYouthCandidates(t *testing.T) {
	p := func(name, gender string, year int) *playerDomain.Player {
		return &playerDomain.Player{FirstName: name, Gender: gender, Birthdate: time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)}
	}
	ev := func(sex, age, status string) *subEventDomain.Event {
		return &subEventDomain.Event{Type: "singles", EventCategory: sex, AgeCategory: age, Status: status}
	}
	parent := &singleTournamentDomain.Tournament{
		StartDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		Events:    []*subEventDomain.Event{ev("men", "u17", ""), ev("men", "u11", ""), ev("women", "u11", ""), ev("men", "u13", "finished"), ev("men", "open", "")},
	}
	categories, got := YouthCandidates(parent, []*playerDomain.Player{
		p("Zoe", "M", 2010), p("Adult", "M", 1990), p("Ana", "F", 2016), p("NoGirlsU17", "F", 2010), p("U13Done", "M", 2014), p("Newborn", "M", 2026),
	})
	if len(categories) != 2 || categories[0] != "u11" || categories[1] != "u17" {
		t.Errorf("categories: %v", categories)
	}
	if len(got) != 2 || got[0].FirstName != "Ana" || got[0].Category != "u11" || got[1].FirstName != "Zoe" {
		t.Errorf("unexpected candidates: %+v", got)
	}
}
