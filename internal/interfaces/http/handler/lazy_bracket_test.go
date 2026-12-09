package handler_test

import (
	"context"
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
)

// The event page leaves the bracket out until its container asks for it.
func TestEventPageLoadsBracketLater(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	cookie := ""
	send := func(method, path, form, target string) string {
		req := httptest.NewRequest(method, path, strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Cookie", cookie)
		if target != "" {
			req.Header.Set("HX-Request", "true")
			req.Header.Set("HX-Target", target)
		}
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		if cookie == "" && len(resp.Cookies()) > 0 {
			cookie = resp.Cookies()[0].Name + "=" + resp.Cookies()[0].Value
		}
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}
	send("POST", "/admin/login", "username=admin&password=password", "")
	for _, name := range []string{"Lazy1", "Lazy2", "Lazy3", "Lazy4"} {
		send("POST", "/players", "firstName="+name+"&lastName=Bracket&gender=M&country=NIC&birthdate=1999-01-01", "")
	}
	players, err := bunRepo.NewPlayerRepository(db).Search(context.Background(), "Lazy")
	if err != nil || len(players) != 4 {
		t.Fatal(len(players), err)
	}
	form := url.Values{"name": {"Lazy Cup"}, "startDate": {"2026-12-08"}, "endDate": {"2026-12-09"}, "divisionIds[]": {"none"},
		"autoSinglesMen": {"on"}, "formatSinglesMen": {"elimination"}}
	for _, p := range players {
		form.Add("participantIdsSinglesMen[]", p.ID)
	}
	send("POST", "/tournaments", form.Encode(), "")
	var id string
	if err := db.NewSelect().Table("events").Column("id").Where("name LIKE ?", "Lazy Cup%").Scan(context.Background(), &id); err != nil {
		t.Fatal(err)
	}

	const waiting = "min-h-96"
	page := send("GET", "/admin/events/"+id, "", "")
	if !strings.Contains(page, waiting) {
		t.Error("the first load should hold the bracket back")
	}
	loaded := send("GET", "/admin/events/"+id, "", "div#bracket-container")
	if strings.Contains(loaded, waiting) || len(loaded) <= len(page) {
		t.Error("the container should get the bracket", len(page), len(loaded))
	}
}
