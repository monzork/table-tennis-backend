package handler_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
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
	do := func(method, url, form string) string {
		req := httptest.NewRequest(method, url, strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(cookie)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, url, resp.StatusCode, body)
		}
		return string(body)
	}
	url := "/admin/tournaments/" + parent.ID + "/auto-enroll"
	if got := do("POST", url, "playerId="+girl.ID); !strings.Contains(got, "Ana Test") || !strings.Contains(got, "Girls U13") {
		t.Errorf("enroll: %s", got)
	}
	// Several at once: each gets its own line.
	if got := do("POST", url, "playerId="+girl.ID+"&playerId="+adult.ID+"&playerId="+uuid.NewString()); strings.Count(got, "<br>") != 2 {
		t.Errorf("batch: %s", got)
	}
	do("POST", url, "")
	do("POST", "/admin/tournaments/"+uuid.NewString()+"/auto-enroll", "playerId="+girl.ID)
	if page := do("GET", "/admin/tournaments/"+parent.ID, ""); !strings.Contains(page, "auto-enroll-result") || !strings.Contains(page, `name="playerId" value="`+girl.ID+`" disabled`) || !strings.Contains(page, `id="tournament-events"`) || strings.Contains(page, `name="playerId" value="`+adult.ID) {
		t.Error("auto-enroll form not rendered")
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
}
