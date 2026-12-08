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
	for birth, want := range map[int]string{2018: "u11", 2016: "u11", 2015: "u13", 2014: "u13", 2013: "u15", 2012: "u15", 2011: "u17", 2010: "u17", 2009: "17-25"} {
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

	one := func(id string) AutoEnrollResult {
		t.Helper()
		res, err := uc.Execute(ctx, "t", []string{id})
		if err != nil || len(res) != 1 {
			t.Fatal(res, err)
		}
		return res[0]
	}
	// A repeated ID is entered once.
	res, err := uc.Execute(ctx, "t", []string{"girl", "girl", "adult"})
	if err != nil || len(res) != 3 || res[0].Err != nil || res[0].Event.ID != "g13" || !errors.Is(res[1].Err, ErrAlreadyEnrolled) || !errors.Is(res[2].Err, ErrNoMatchingEvent) {
		t.Fatalf("batch: %+v %v", res, err)
	}
	for id, want := range map[string]error{"boy": ErrNoMatchingEvent, "ph": ErrSuspectBirthdate} {
		if got := one(id).Err; !errors.Is(got, want) {
			t.Errorf("%s: got %v want %v", id, got, want)
		}
	}
	if one("nobody").Err == nil {
		t.Error("expected unknown player error")
	}
	parents.getByIDDeepErr = errors.New("db")
	if _, err := uc.Execute(ctx, "t", []string{"girl"}); err == nil {
		t.Error("expected tournament error")
	}
}

func TestEnrollOptions(t *testing.T) {
	p := func(name, gender string, year int) *playerDomain.Player {
		return &playerDomain.Player{FirstName: name, Gender: gender, Birthdate: time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)}
	}
	ev := func(sex, age, status string) *subEventDomain.Event {
		return &subEventDomain.Event{Type: "singles", EventCategory: sex, AgeCategory: age, Status: subEventDomain.Status(status)}
	}
	parent := &singleTournamentDomain.Tournament{
		StartDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		Events:    []*subEventDomain.Event{ev("men", "u17", ""), ev("men", "u11", ""), ev("women", "u11", ""), ev("men", "u13", "finished"), ev("men", "open", "")},
	}
	// Playing up: shown as enrolled in the older event.
	inEvent := p("InU17", "F", 2016)
	inEvent.ID = "in"
	parent.Events[0].Participants = []*playerDomain.Player{inEvent}
	categories, events, all := EnrollOptions(parent, []*playerDomain.Player{
		p("Zoe", "M", 2010), p("Adult", "M", 1990), p("Ana", "F", 2016), p("NoGirlsU17", "F", 2010), p("U13Done", "M", 2014), p("Newborn", "M", 2026), inEvent,
	})
	// Everyone is listed; only some can be placed without picking an event.
	var got []EnrollCandidate
	for _, c := range all {
		if c.Auto {
			got = append(got, c)
		}
	}
	if len(events) != 4 || len(all) != 7 {
		t.Errorf("events %d, players %d", len(events), len(all))
	}
	if len(categories) != 2 || categories[0] != "u11" || categories[1] != "u17" {
		t.Errorf("categories: %v", categories)
	}
	if len(got) != 3 || got[0].FirstName != "Ana" || got[0].Category != "u11" || got[0].EnrolledIn != "" || got[1].EnrolledIn != "u17" || got[2].FirstName != "Zoe" {
		t.Errorf("unexpected candidates: %+v", got)
	}
}

func TestAutoEnrollIntoChosenEvent(t *testing.T) {
	players := newMockPlayerRepo()
	born := func(y int) time.Time { return time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC) }
	players.players["woman"] = &playerDomain.Player{ID: "woman", Gender: "F", Birthdate: born(2000)}
	players.players["man"] = &playerDomain.Player{ID: "man", Gender: "M", Birthdate: born(1980)}
	start := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	events := newMockRepo()
	parent := &singleTournamentDomain.Tournament{ID: "t", StartDate: start}
	for id, category := range map[string][2]string{"men": {"men", "open"}, "women": {"women", "open"}, "u13": {"men", "u13"}} {
		e := &subEventDomain.Event{ID: id, Type: "singles", EventCategory: category[0], AgeCategory: category[1], StartDate: start}
		events.events[id] = e
		parent.Events = append(parent.Events, e)
	}
	parents := newMockSingleTournamentRepo()
	parents.tournaments["t"] = parent
	uc := NewAutoEnrollUseCase(parents, players, NewEnrollPlayerUseCase(events, players, nil))
	ctx := context.Background()

	for _, tc := range []struct {
		event, player string
		want          error
	}{
		{"men", "woman", nil},
		{"men", "woman", ErrAlreadyEnrolled},
		{"women", "woman", nil}, // she may play both
		{"women", "man", ErrWomenOnly},
		{"u13", "man", ErrAgeNotEligible},
	} {
		res, err := uc.ExecuteInto(ctx, "t", tc.event, []string{tc.player})
		if err != nil || !errors.Is(res[0].Err, tc.want) {
			t.Errorf("%s into %s: %v %v", tc.player, tc.event, res, err)
		}
	}
	if res, err := uc.ExecuteInto(ctx, "t", "men", []string{"nobody"}); err != nil || res[0].Err == nil {
		t.Error("expected unknown player error")
	}
	if _, err := uc.ExecuteInto(ctx, "t", "elsewhere", []string{"man"}); !errors.Is(err, ErrNoMatchingEvent) {
		t.Errorf("event of another tournament: %v", err)
	}
	if err := NewEnrollPlayerUseCase(events, players, nil).Execute(ctx, "women", "man"); err == nil {
		t.Error("enroll must keep men out of women's events")
	}
	parents.getByIDDeepErr = errors.New("db")
	if _, err := uc.ExecuteInto(ctx, "t", "men", []string{"man"}); err == nil {
		t.Error("expected tournament error")
	}
}

type countingDraw struct {
	calls []string
	err   error
}

func (c *countingDraw) Execute(_ context.Context, id string) error {
	c.calls = append(c.calls, id)
	return c.err
}

func TestAutoEnrollDrawsOncePerEvent(t *testing.T) {
	players := newMockPlayerRepo()
	for _, id := range []string{"a", "b", "c"} {
		players.players[id] = &playerDomain.Player{ID: id, Gender: "M", Birthdate: time.Date(2014, 1, 1, 0, 0, 0, 0, time.UTC)}
	}
	start := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	ev := &subEventDomain.Event{ID: "e", Type: "singles", EventCategory: "men", AgeCategory: "u13", StartDate: start}
	events := newMockRepo()
	events.events["e"] = ev
	parents := newMockSingleTournamentRepo()
	parents.tournaments["t"] = &singleTournamentDomain.Tournament{ID: "t", StartDate: start, Events: []*subEventDomain.Event{ev}}
	draw := &countingDraw{err: errors.New("locked")}
	uc := NewAutoEnrollUseCase(parents, players, NewEnrollPlayerUseCase(events, players, nil)).WithGroupDraw(draw)
	res, err := uc.Execute(context.Background(), "t", []string{"a", "b", "c", "nobody"})
	if err != nil || len(draw.calls) != 1 || !res[0].NotDrawn || !res[2].NotDrawn || res[3].NotDrawn {
		t.Errorf("calls=%v res=%+v err=%v", draw.calls, res, err)
	}
}
