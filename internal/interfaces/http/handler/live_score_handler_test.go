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

// A table's QR code names the event and the table, not a match: its scoreboard
// finds the match playing there each time, so one code serves the table all day.
func TestTableLiveScore(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	eventID, firstID := seedLiveMatch(t, db)
	path := "/score/e/" + eventID + "/table/3/live"

	do := func(method, path, body string) (int, liveResponse) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", web.MIMEApplicationJSON)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		var r liveResponse
		_ = json.Unmarshal(raw, &r)
		return resp.StatusCode, r
	}

	// The page is told to post to the table, and says which match it shows.
	_, page := func() (int, string) {
		resp, _ := app.Test(httptest.NewRequest("GET", path, nil), -1)
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}()
	if !strings.Contains(page, `"postUrl":"`+path+`"`) || !strings.Contains(page, firstID) {
		t.Error("the table's page posts to the table's own address")
	}

	// Points are found by table, with or without the match the page shows.
	if code, r := do("POST", path, `{"matchId":"`+firstID+`","base":[],"sets":[{"a":2,"b":1}]}`); code != 200 || len(r.Sets) != 1 || r.Sets[0].A != 2 {
		t.Fatalf("point by table: %d %+v", code, r)
	}
	if code, r := do("POST", path, `{}`); code != 200 || len(r.Sets) != 1 {
		t.Errorf("a refresh without a match id answers for the table's match: %d %+v", code, r)
	}
	if code, r := do("POST", "/score/"+firstID+"/live", `{}`); code != 200 || r.Sets[0].A != 2 {
		t.Errorf("the same score by match id: %d %+v", code, r)
	}

	// The match ends and leaves the table: its page still gets the result, and a free table has none to give.
	won := `[{"a":11,"b":2},{"a":11,"b":3},{"a":11,"b":4}]`
	if code, r := do("POST", path, `{"matchId":"`+firstID+`","base":[{"a":2,"b":1}],"sets":`+won+`}`); code != 200 || r.Status != "finished" {
		t.Fatalf("finishing by table: %d %+v", code, r)
	}
	if code, r := do("POST", path, `{"matchId":"`+firstID+`"}`); code != 200 || r.Status != "finished" || len(r.Sets) != 3 {
		t.Errorf("a finished match still answers for its page: %d %+v", code, r)
	}
	if code, _ := do("POST", path, `{}`); code != 404 {
		t.Errorf("a table with no match and no id has nothing to say, got %d", code)
	}
	if code, _ := do("POST", path, `{"matchId":"not-a-uuid"}`); code != 404 {
		t.Errorf("an unknown match id on an empty table, got %d", code)
	}

	// The next match starts on the table: the old page is told, the new one carries on.
	ctx := context.Background()
	a, b, next := uuid.New(), uuid.New(), uuid.New()
	for _, p := range []*bunRepo.PlayerModel{{ID: a, FirstName: "Cy", LastName: "Tres", SinglesElo: 1000, DoublesElo: 1000}, {ID: b, FirstName: "Di", LastName: "Cuatro", SinglesElo: 1000, DoublesElo: 1000}} {
		if _, err := db.NewInsert().Model(p).Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}
	table := 3
	ev, _ := uuid.Parse(eventID)
	if _, err := db.NewInsert().Model(&bunRepo.MatchModel{ID: next, EventID: ev, MatchType: "singles", TeamAPlayer1ID: a, TeamBPlayer1ID: b, Status: "in_progress", Stage: "group", TableNumber: &table}).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if code, r := do("POST", path, `{"matchId":"`+firstID+`"}`); code != 409 || r.Error != "moved" {
		t.Errorf("the old page is told the table moved on: %d %+v", code, r)
	}
	if code, r := do("POST", path, `{"matchId":"`+next.String()+`","base":[],"sets":[{"a":1,"b":0}]}`); code != 200 || len(r.Sets) != 1 {
		t.Errorf("the new match is scored by table: %d %+v", code, r)
	}

	for p, want := range map[string]int{
		"/score/e/" + eventID + "/table/0/live": 400,
		"/score/e/nope/table/3/live":            400,
		"/score/e/" + eventID + "/table/x/live": 400,
	} {
		if code, _ := do("POST", p, `{}`); code != want {
			t.Errorf("POST %s: expected %d, got %d", p, want, code)
		}
	}
	if code, _ := do("POST", path, `{`); code != 400 {
		t.Errorf("bad body: got %d", code)
	}
}
