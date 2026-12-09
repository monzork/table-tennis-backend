package handler_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"

	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

type liveResponse struct {
	Sets []struct {
		A int `json:"a"`
		B int `json:"b"`
	} `json:"sets"`
	Status string `json:"status"`
	Winner string `json:"winner"`
	Error  string `json:"error"`
}

func seedLiveMatch(t *testing.T, db *bun.DB) (eventID, matchID string) {
	t.Helper()
	ctx := context.Background()
	insert := func(model any) {
		t.Helper()
		if _, err := db.NewInsert().Model(model).Exec(ctx); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	a, b := uuid.New(), uuid.New()
	insert(&bunRepo.PlayerModel{ID: a, FirstName: "Ana", LastName: "Uno", SinglesElo: 1000, DoublesElo: 1000})
	insert(&bunRepo.PlayerModel{ID: b, FirstName: "Bea", LastName: "Dos", SinglesElo: 1000, DoublesElo: 1000})
	ev, m := uuid.New(), uuid.New()
	insert(&bunRepo.EventModel{ID: ev, Name: "Live", Type: "singles", Format: "elimination", Status: "in_progress"})
	table := 3
	insert(&bunRepo.MatchModel{ID: m, EventID: ev, MatchType: "singles", TeamAPlayer1ID: a, TeamBPlayer1ID: b, Status: "in_progress", Stage: "group", TableNumber: &table})
	return ev.String(), m.String()
}

func TestLiveScore(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	eventID, matchID := seedLiveMatch(t, db)

	do := func(method, path, body string) (int, string) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", web.MIMEApplicationJSON)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
	post := func(body string, wantCode int) liveResponse {
		t.Helper()
		code, raw := do("POST", "/score/"+matchID+"/live", body)
		if code != wantCode {
			t.Fatalf("POST %s: expected %d, got %d %s", body, wantCode, code, raw)
		}
		var r liveResponse
		if err := json.Unmarshal([]byte(raw), &r); err != nil {
			t.Fatalf("decode %q: %v", raw, err)
		}
		return r
	}

	t.Run("pages", func(t *testing.T) {
		for path, want := range map[string]int{
			"/score/" + matchID + "/live":             200,
			"/score/e/" + eventID + "/table/3/live":   200,
			"/score/e/" + eventID + "/table/9/live":   200, // free table
			"/score/e/" + eventID + "/table/0/live":   400,
			"/score/e/nope/table/3/live":              400,
			"/score/not-a-uuid/live":                  400,
			"/score/" + uuid.New().String() + "/live": 404,
		} {
			if code, body := do("GET", path, ""); code != want {
				t.Errorf("GET %s: expected %d, got %d %s", path, want, code, body)
			}
		}
	})

	t.Run("bad requests", func(t *testing.T) {
		if code, _ := do("POST", "/score/not-a-uuid/live", `{}`); code != 400 {
			t.Errorf("bad id: got %d", code)
		}
		if code, _ := do("POST", "/score/"+uuid.New().String()+"/live", `{}`); code != 404 {
			t.Errorf("unknown match: got %d", code)
		}
		post(`{`, 400)
		post(`{"base":[],"sets":[{"a":20,"b":1}]}`, 422)
	})

	t.Run("point by point to the end", func(t *testing.T) {
		if r := post(`{}`, 200); len(r.Sets) != 0 || r.Status != "in_progress" {
			t.Fatalf("unexpected initial state %+v", r)
		}
		if r := post(`{"base":[],"sets":[{"a":1,"b":0}]}`, 200); len(r.Sets) != 1 || r.Sets[0].A != 1 {
			t.Fatalf("point not saved: %+v", r)
		}
		// A retry of the same score succeeds; a stale device is told the truth.
		post(`{"base":[],"sets":[{"a":1,"b":0}]}`, 200)
		if r := post(`{"base":[],"sets":[{"a":0,"b":1}]}`, 409); r.Error != "conflict" || r.Sets[0].A != 1 {
			t.Fatalf("expected conflict with stored score, got %+v", r)
		}
		// Taking the only point back empties the score.
		post(`{"base":[{"a":1,"b":0}],"sets":[]}`, 200)

		won := `[{"a":11,"b":2},{"a":11,"b":3},{"a":11,"b":4}]`
		if r := post(`{"base":[],"sets":`+won+`}`, 200); r.Status != "finished" || r.Winner != "A" {
			t.Fatalf("expected A to win, got %+v", r)
		}
		if r := post(`{"base":`+won+`,"sets":[]}`, 409); r.Error != "closed" {
			t.Fatalf("a finished match must stay closed, got %+v", r)
		}
	})
}
