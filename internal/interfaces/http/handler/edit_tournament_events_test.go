package handler_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/domain/tournament"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
)

func TestEditTournamentEvents(t *testing.T) {
	s := newSim(t)
	ctx := context.Background()
	day := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	name := "Edit " + uuid.NewString()[:6]
	parent, err := tournament.NewTournament(uuid.NewString(), name, []string{"none"}, true, day, day)
	if err != nil {
		t.Fatal(err)
	}
	parents := bunRepo.NewTournamentRepository(s.db, s.events)
	if err := parents.Save(ctx, parent); err != nil {
		t.Fatal(err)
	}
	url_ := "/tournaments/" + parent.ID
	base := func() url.Values {
		return url.Values{"editEvents": {"1"}, "name": {name}, "startDate": {"2026-12-05"}, "endDate": {"2026-12-05"}, "numTables": {"4"}, "skipElo": {"on"}}
	}
	load := func() map[string]*event.Event {
		p, err := parents.GetByID(ctx, parent.ID)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]*event.Event{}
		for _, e := range p.Events {
			out[e.Type+" "+e.EventCategory+" "+e.AgeCategory] = e
		}
		return out
	}

	// Ticking a youth box makes both sexes; adding a category makes one event.
	form := base()
	form["youthCategories[]"] = []string{"u11", "u13"}
	form["addCategories[]"] = []string{"doublesMixed", "teamsMen"}
	if code, body := s.do("PUT", url_, form); code != 302 {
		t.Fatal(code, body)
	}
	got := load()
	if len(got) != 6 || got["singles women u13"] == nil || got["teams men open"] == nil {
		t.Fatalf("created: %v", got)
	}
	if code, page := s.do("GET", "/admin/tournaments/"+parent.ID+"/edit", nil); code != 200 || !strings.Contains(page, `name="addCategories[]" value="singlesMen"`) || strings.Contains(page, `value="teamsMen"`) || !strings.Contains(page, `value="u13" checked`) || !strings.Contains(page, `hx-boost="false" class="block`) {
		t.Errorf("form: %d %s", code, page)
	}

	// Unticking removes the empty pair, rows change and remove, and the new
	// name, date and table count reach the events.
	boys := got["singles men u13"]
	form = base()
	name2 := name + " II"
	form.Set("name", name2)
	form.Set("startDate", "2026-12-04")
	form.Set("numTables", "6")
	form["youthCategories[]"] = []string{"u13"}
	form["eventIds[]"] = []string{boys.ID, got["teams men open"].ID}
	form.Set("format_"+boys.ID, "round_robin")
	form.Set("passCount_"+boys.ID, "3")
	form.Set("remove_"+got["teams men open"].ID, "on")
	if code, body := s.do("PUT", url_, form); code != 302 {
		t.Fatal(code, body)
	}
	got = load()
	b := got["singles men u13"]
	if len(got) != 3 || b.Format != "round_robin" || b.GroupPassCount != 3 || b.NumTables != 6 || !strings.HasPrefix(b.Name, name2+" - ") || b.StartDate.Day() != 4 {
		t.Fatalf("changed: %d %+v", len(got), b)
	}

	// Turning ranking on with no division is allowed: Elo counts, no division split.
	form = base()
	form.Del("skipElo")
	if code, body := s.do("PUT", url_, form); code != 302 {
		t.Fatalf("no division: %d %s", code, body)
	}
	if p, _ := parents.GetByID(ctx, parent.ID); p.SkipElo || len(p.DivisionIDs) != 1 || p.DivisionIDs[0] != "none" {
		t.Errorf("no division not stored as none: %+v", p)
	}
	form["divisionIds[]"] = []string{uuid.NewString()}
	form["youthCategories[]"] = []string{"u13"}
	if code, body := s.do("PUT", url_, form); code != 302 {
		t.Fatal(code, body)
	}
	if p, _ := parents.GetByID(ctx, parent.ID); p.SkipElo || len(p.DivisionIDs) != 1 || p.Events[0].SkipElo {
		t.Errorf("ranking not applied: %+v", p)
	}

	// An event with players cannot be removed.
	kid := newKid(t, s, "M")
	full, err := s.events.GetByID(ctx, load()["singles men u13"].ID)
	if err != nil {
		t.Fatal(err)
	}
	full.Participants = append(full.Participants, kid)
	if err := s.events.Update(ctx, full); err != nil {
		t.Fatal(err)
	}
	form = base()
	if code, body := s.do("PUT", url_, form); code != 400 || !strings.Contains(body, "cannot remove") {
		t.Errorf("remove with players: %d %s", code, body)
	}
	if len(load()) != 3 {
		t.Error("a refused edit changed events")
	}
}

func newKid(t *testing.T, s *sim, gender string) *playerDomain.Player {
	t.Helper()
	p := &playerDomain.Player{ID: uuid.NewString(), FirstName: "Edit", LastName: uuid.NewString()[:6], Gender: gender, Country: "NIC",
		Birthdate: time.Date(2014, 1, 1, 0, 0, 0, 0, time.UTC), SinglesElo: 1000}
	if err := bunRepo.NewPlayerRepository(s.db).Save(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	return p
}
