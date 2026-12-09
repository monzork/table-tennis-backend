package handler_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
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

func TestTournamentAutoEnroll(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	players := bunRepo.NewPlayerRepository(db)
	girl := &playerDomain.Player{ID: uuid.NewString(), FirstName: "Ana", LastName: "Test", Gender: "F", Birthdate: time.Date(2014, 5, 1, 0, 0, 0, 0, time.UTC)}
	if err := players.Save(ctx, girl); err != nil {
		t.Fatal(err)
	}
	adult := &playerDomain.Player{ID: uuid.NewString(), FirstName: "Old", LastName: "Timer", Gender: "M", Birthdate: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := players.Save(ctx, adult); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	parent, err := tournament.NewTournament(uuid.NewString(), "Youth", []string{"none"}, true, start, start)
	if err != nil {
		t.Fatal(err)
	}
	child, err := event.NewEvent(uuid.NewString(), "Youth - Girls U13", "singles", "groups_elimination", "women", "u13", start, start, nil, 2, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	child.TournamentID = &parent.ID
	parent.Events = []*event.Event{child}
	if err := bunRepo.NewTournamentRepository(db, bunRepo.NewEventRepository(db)).Save(ctx, parent); err != nil {
		t.Fatal(err)
	}

	login := httptest.NewRequest("POST", "/admin/login", strings.NewReader("username=admin&password=password"))
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginResp, err := app.Test(login, -1)
	if err != nil || len(loginResp.Cookies()) == 0 {
		t.Fatal("login failed", err)
	}
	cookie := loginResp.Cookies()[0]
	var trigger string // HX-Trigger of the last response
	do := func(method, url, form string) string {
		req := httptest.NewRequest(method, url, strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(cookie)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		trigger = resp.Header.Get("HX-Trigger")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, url, resp.StatusCode, body)
		}
		return string(body)
	}
	url := "/admin/tournaments/" + parent.ID + "/auto-enroll"
	// A sign-up is a success toast, leaving nothing to read on the page.
	got := do("POST", url, "playerId="+girl.ID)
	if got != "" || !strings.Contains(trigger, "Ana Test") || !strings.Contains(trigger, "Girls U13") || !strings.Contains(trigger, `"type": "success"`) || !strings.Contains(trigger, "youth-enrolled") {
		t.Errorf("enroll: %q %s", got, trigger)
	}
	// Several at once: each gets its own line.
	if got := do("POST", url, "playerId="+girl.ID+"&playerId="+adult.ID+"&playerId="+uuid.NewString()); strings.Count(got, "<br>") != 2 {
		t.Errorf("batch: %s", got)
	}
	do("POST", url, "")
	do("POST", "/admin/tournaments/"+uuid.NewString()+"/auto-enroll", "playerId="+girl.ID)
	page := do("GET", "/admin/tournaments/"+parent.ID, "")
	if !strings.Contains(page, "auto-enroll-result") || !strings.Contains(page, `name="playerId" value="`+girl.ID+`" disabled`) || !strings.Contains(page, `id="tournament-events"`) || !strings.Contains(page, `data-gender="M" data-auto=""`) {
		t.Error("auto-enroll form not rendered")
	}
	// Without this the boosted "manage bracket" links never leave the page.
	if !strings.Contains(page, `<a href="/admin/events/`) || !strings.Contains(page, `hx-boost="false" class="inline-flex`) {
		t.Error("event links inherit the refresh settings")
	}
}

// Without age brackets the admin picks the category, and a woman may be put in
// a men's event.
func TestTournamentAddToChosenCategory(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	players := bunRepo.NewPlayerRepository(db)
	born := time.Date(2000, 5, 1, 0, 0, 0, 0, time.UTC)
	woman := &playerDomain.Player{ID: uuid.NewString(), FirstName: "Ana", LastName: "Test", Gender: "F", Birthdate: born}
	man := &playerDomain.Player{ID: uuid.NewString(), FirstName: "Luis", LastName: "Test", Gender: "M", Birthdate: born}
	for _, p := range []*playerDomain.Player{woman, man} {
		if err := players.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	parent, err := tournament.NewTournament(uuid.NewString(), "Grand Prix", []string{"none"}, true, start, start)
	if err != nil {
		t.Fatal(err)
	}
	for _, category := range []string{"men", "women"} {
		child, err := event.NewEvent(uuid.NewString(), "Grand Prix - "+category, "singles", "groups_elimination", category, "open", start, start, nil, 2, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		child.TournamentID = &parent.ID
		parent.Events = append(parent.Events, child)
	}
	if err := bunRepo.NewTournamentRepository(db, bunRepo.NewEventRepository(db)).Save(ctx, parent); err != nil {
		t.Fatal(err)
	}
	login := httptest.NewRequest("POST", "/admin/login", strings.NewReader("username=admin&password=password"))
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginResp, err := app.Test(login, -1)
	if err != nil || len(loginResp.Cookies()) == 0 {
		t.Fatal("login failed", err)
	}
	do := func(method, url, form string) (string, string) {
		req := httptest.NewRequest(method, url, strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(loginResp.Cookies()[0])
		resp, err := app.Test(req, -1)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatal(method, url, err)
		}
		body, _ := io.ReadAll(resp.Body)
		return string(body), resp.Header.Get("HX-Trigger")
	}
	men, women := parent.Events[0].ID, parent.Events[1].ID
	url := "/admin/tournaments/" + parent.ID + "/auto-enroll"
	if body, trigger := do("POST", url, "eventId="+men+"&playerId="+woman.ID); body != "" || !strings.Contains(trigger, "Ana Test") {
		t.Errorf("woman into men's: %q %s", body, trigger)
	}
	if body, trigger := do("POST", url, "eventId="+women+"&playerId="+man.ID); body == "" || trigger != "" {
		t.Errorf("man into women's: %q %s", body, trigger)
	}
	page, _ := do("GET", "/admin/tournaments/"+parent.ID, "")
	for _, want := range []string{`id="youth-event"`, `value="` + women + `" data-category="women"`, `data-events="` + men + `"`} {
		if !strings.Contains(page, want) {
			t.Errorf("sign-up box: missing %s", want)
		}
	}
}

func TestTournamentCreateYouthBoxes(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	login := httptest.NewRequest("POST", "/admin/login", strings.NewReader("username=admin&password=password"))
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginResp, err := app.Test(login, -1)
	if err != nil || len(loginResp.Cookies()) == 0 {
		t.Fatal("login failed", err)
	}
	create := func(name, form string) []string {
		req := httptest.NewRequest("POST", "/tournaments", strings.NewReader("name="+name+"&startDate=2026-12-05&endDate=2026-12-06&skipElo=on&"+form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(loginResp.Cookies()[0])
		resp, err := app.Test(req, -1)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatal("create failed", err, resp.StatusCode)
		}
		var got []string
		err = db.NewSelect().TableExpr("events AS e").ColumnExpr("e.event_category || ':' || e.age_category").
			Join("JOIN tournaments AS t ON t.id = e.tournament_id").Where("t.name = ?", name).OrderExpr("1").Scan(context.Background(), &got)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := strings.Join(create("YouthOnly", "youthCategories[]=u11&youthCategories[]=u17"), " "); got != "men:u11 men:u17 women:u11 women:u17" {
		t.Errorf("youth only: %s", got)
	}
	if got := strings.Join(create("YouthAndOpen", "autoSinglesMen=on&youthCategories[]=u13"), " "); got != "men:open men:u13 women:u13" {
		t.Errorf("with open: %s", got)
	}

	// The event list can be filtered by the ages the tournament runs.
	var id string
	if err := db.NewSelect().TableExpr("tournaments").Column("id").Where("name = ?", "YouthAndOpen").Scan(context.Background(), &id); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/admin/tournaments/"+id, nil)
	req.AddCookie(loginResp.Cookies()[0])
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	for _, want := range []string{`id="event-age"`, `<option value="open">`, `<option value="u13">U-13</option>`, `data-event-age="u13"`} {
		if !strings.Contains(string(page), want) {
			t.Errorf("event age filter: missing %s", want)
		}
	}
}

// Adding a batch draws the groups once, keeping department mates apart.
func TestAutoEnrollDrawsGroupsByDepartment(t *testing.T) {
	s := newSim(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	parent, err := tournament.NewTournament(uuid.NewString(), "Draw "+uuid.NewString()[:6], []string{"none"}, true, start, start)
	if err != nil {
		t.Fatal(err)
	}
	child, err := event.NewEvent(uuid.NewString(), parent.Name+" U13", "singles", "groups_elimination", "men", "u13", start, start, nil, 2, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	child.TournamentID, parent.Events = &parent.ID, []*event.Event{child}
	if err := bunRepo.NewTournamentRepository(s.db, s.events).Save(ctx, parent); err != nil {
		t.Fatal(err)
	}
	players := bunRepo.NewPlayerRepository(s.db)
	form := url.Values{}
	// Four departments with two players each: 8 players, 2 groups, no clash needed.
	for i := 0; i < 8; i++ {
		p := &playerDomain.Player{ID: uuid.NewString(), FirstName: "Kid", LastName: fmt.Sprint(i), Gender: "M", Country: "NIC",
			Department: []string{"RACCN", "RACCS", "Managua", "Leon"}[i/2], Birthdate: time.Date(2014, 1, 1, 0, 0, 0, 0, time.UTC), SinglesElo: 1000}
		if err := players.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		form.Add("playerId", p.ID)
	}
	for round := 0; round < 5; round++ {
		if code, body := s.do("POST", "/admin/tournaments/"+parent.ID+"/auto-enroll", form); code != 200 {
			t.Fatal(code, body)
		}
		got, err := s.events.GetByID(ctx, child.ID)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		if len(got.Groups) != 2 {
			t.Fatalf("groups: %d", len(got.Groups))
		}
		for _, g := range got.Groups {
			departments := map[string]bool{}
			for _, p := range g.Players {
				if departments[p.Department] || seen[p.ID] {
					t.Errorf("%s repeats %s or a player", g.Name, p.Department)
				}
				departments[p.Department], seen[p.ID] = true, true
			}
		}
		if len(seen) != 8 {
			t.Fatalf("placed %d of 8", len(seen))
		}
		// Redraw again from scratch to check it is not luck.
		if code, body := s.do("POST", "/admin/events/"+child.ID+"/regenerate-seeds", url.Values{}); code != 200 {
			t.Fatal(code, body)
		}
	}
}
