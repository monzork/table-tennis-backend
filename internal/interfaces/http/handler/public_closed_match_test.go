package handler_test

import (
	"context"
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"

	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
)

// Without login or PIN, a match can be scored until it is finished; after that
// neither a new score nor a restart may change it.
func TestPublicCannotReopenFinishedMatch(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	_, matchID := seedLiveMatch(t, db)

	post := func(path string, form url.Values) (int, string) {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", web.MIMEApplicationForm)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	// Three straight sets: the most a best-of-five allows once clinched.
	sets := func(a, b string) url.Values {
		return url.Values{"matchId": {matchID}, "scores[]_a": {a, a, a}, "scores[]_b": {b, b, b}}
	}
	winner := func() string {
		t.Helper()
		var m bunRepo.MatchModel
		if err := db.NewSelect().Model(&m).Where("id = ?", matchID).Scan(context.Background()); err != nil {
			t.Fatal(err)
		}
		if m.Status != "finished" || m.WinnerTeam == nil {
			t.Fatalf("match is %q, want finished with a winner", m.Status)
		}
		return *m.WinnerTeam
	}

	post("/public/matches/score/update", sets("11", "1"))
	if got := winner(); got != "A" {
		t.Fatalf("winner = %s, want A", got)
	}

	post("/public/matches/score/update", sets("1", "11"))
	if code, _ := post("/public/matches/"+matchID+"/start", nil); code != web.StatusBadRequest {
		t.Errorf("restarting a finished match: got %d, want 400", code)
	}
	if got := winner(); got != "A" {
		t.Errorf("a finished result was changed to %s", got)
	}
}
