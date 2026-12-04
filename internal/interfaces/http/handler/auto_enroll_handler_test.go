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
	do("POST", url, "playerId="+girl.ID) // already enrolled
	do("POST", url, "playerId="+uuid.NewString())
	if page := do("GET", "/admin/tournaments/"+parent.ID, ""); !strings.Contains(page, "auto-enroll-result") || !strings.Contains(page, "(F, 2014)") {
		t.Error("auto-enroll form not rendered")
	}
}
