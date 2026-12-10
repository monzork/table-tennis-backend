package handler_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"net/url"
	"strings"
	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"
	"time"

	"table-tennis-backend/internal/interfaces/http/handler"

	"github.com/gorilla/websocket"
)

// watchBroadcasts connects a viewer to the event's live channel and returns a
// function that collects the JSON messages sent since the last call.
func watchBroadcasts(t *testing.T, eventID string) func() []map[string]string {
	t.Helper()
	srv := web.New(web.Config{})
	srv.Get("/ws/brackets/:tournamentId", web.WebSocket(handler.WsBracketHandler))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Listener(ln)
	t.Cleanup(func() { srv.Shutdown(context.Background()) })

	conn, _, err := websocket.DefaultDialer.Dial("ws://"+ln.Addr().String()+"/ws/brackets/"+eventID, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	waitForViewers(t, eventID, 1) // the hub has registered the viewer

	// A read that times out poisons the connection, so one goroutine reads
	// for good and the returned function drains what it has delivered.
	msgs := make(chan map[string]string, 64)
	go func() {
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg map[string]string
			if json.Unmarshal(raw, &msg) == nil { // the rest is out-of-band HTML
				msgs <- msg
			}
		}
	}()
	return func() []map[string]string {
		// Broadcasts are written in order and before the request that caused
		// them returns, so a marker sent now arrives after everything pending.
		const marker = "drain-marker"
		handler.GlobalBracketHub.Broadcast(eventID, map[string]string{marker: "1"})
		var out []map[string]string
		timeout := time.After(5 * time.Second)
		for {
			select {
			case m := <-msgs:
				if _, ok := m[marker]; ok {
					return out
				}
				out = append(out, m)
			case <-timeout:
				t.Error("timed out waiting for the broadcasts to arrive")
				return out
			}
		}
	}
}

func find(msgs []map[string]string, key string) map[string]string {
	for _, m := range msgs {
		if _, ok := m[key]; ok {
			return m
		}
	}
	return nil
}

func TestScoreBroadcastPayload(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	eventID, matchID := seedLiveMatch(t, db)
	next := watchBroadcasts(t, eventID)

	live := func(base, sets string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/score/"+matchID+"/live", strings.NewReader(`{"base":`+base+`,"sets":`+sets+`}`))
		req.Header.Set("Content-Type", web.MIMEApplicationJSON)
		if resp, err := app.Test(req, -1); err != nil || resp.StatusCode != 200 {
			t.Fatalf("live %s: %v %v", sets, resp, err)
		}
	}

	t.Run("a point inside a set reports the sets won, without names or a finish", func(t *testing.T) {
		live(`[]`, `[{"a":5,"b":3}]`)
		m := find(next(), "scoreA")
		if m == nil || m["scoreA"] != "0" || m["scoreB"] != "0" || m["matchId"] != matchID {
			t.Fatalf("want scoreA/scoreB 0/0 for the match, got %v", m)
		}
		if m["matchStatus"] != "" || m["message"] != "" {
			t.Fatalf("an in-progress point must not announce a result: %v", m)
		}
	})

	t.Run("winning a set changes the reported score", func(t *testing.T) {
		live(`[{"a":5,"b":3}]`, `[{"a":11,"b":3}]`)
		m := find(next(), "scoreA")
		if m == nil || m["scoreA"] != "1" || m["scoreB"] != "0" {
			t.Fatalf("want 1/0, got %v", m)
		}
	})

	t.Run("finishing the match announces the result and the end of the group stage", func(t *testing.T) {
		live(`[{"a":11,"b":3}]`, `[{"a":11,"b":3},{"a":11,"b":4},{"a":11,"b":5}]`)
		msgs := next()
		fin := find(msgs, "matchStatus")
		if fin == nil || fin["matchStatus"] != "finished" || !strings.Contains(fin["message"], "Ana") || !strings.Contains(fin["message"], "Bea") {
			t.Fatalf("want a finished notice naming both players, got %v", fin)
		}
		if _, hasScore := fin["scoreA"]; hasScore {
			t.Fatalf("a finished match must not carry the skip-reload score: %v", fin)
		}
		if g := find(msgs, "event"); g == nil || g["event"] != "group_stage_finished" {
			t.Fatalf("the only group match finished, want group_stage_finished, got %v", msgs)
		}
	})
}

// A second tap of "save" with the same sets changes nothing, so it must not
// announce anything either; a real change still does.
func TestPublicScoreDoubleSubmit(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	eventID, matchID := seedLiveMatch(t, db)
	next := watchBroadcasts(t, eventID)
	save := func(scores ...string) {
		t.Helper()
		// The form sends each set as a pair of fields.
		form := url.Values{"matchId": {matchID}, "tournamentId": {eventID}}
		for _, sc := range scores {
			ab := strings.Split(sc, "-")
			form.Add("scores[]_a", ab[0])
			form.Add("scores[]_b", ab[1])
		}
		req := httptest.NewRequest("POST", "/public/matches/score/update", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		resp, err := app.Test(req, -1)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("save %v: %v %v", scores, resp, err)
		}
		if resp.Header.Get("HX-Trigger") == "" {
			t.Fatal("an in-progress save still answers with its toast")
		}
	}

	save("11-5")
	if find(next(), "matchId") == nil {
		t.Fatal("the first save is announced")
	}
	save("11-5")
	if msgs := next(); len(msgs) != 0 {
		t.Fatalf("the same sets again must not be announced, got %v", msgs)
	}
	save("11-5", "7-4")
	if find(next(), "matchId") == nil {
		t.Fatal("a changed score is announced")
	}
}

// A point inside a set leaves every board as it was, so the boards built
// earlier stay cached; winning a set (or finishing) drops them.
func TestLivePointKeepsBoardsUnlessTheyChange(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	eventID, matchID := seedLiveMatch(t, db)
	builds := 0
	cache := event.NewBoardCache[int]()
	get := func() { cache.Get(eventID, func() (int, error) { builds++; return builds, nil }) }
	live := func(base, sets string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/score/"+matchID+"/live", strings.NewReader(`{"base":`+base+`,"sets":`+sets+`}`))
		req.Header.Set("Content-Type", web.MIMEApplicationJSON)
		if resp, err := app.Test(req, -1); err != nil || resp.StatusCode != 200 {
			t.Fatalf("live %s: %v %v", sets, resp, err)
		}
	}
	stays := func(what string, fn func()) {
		t.Helper()
		get()
		before := builds
		fn()
		get()
		if builds != before {
			t.Fatalf("%s: the cached board must stay valid", what)
		}
	}
	drops := func(what string, fn func()) {
		t.Helper()
		get()
		before := builds
		fn()
		get()
		if builds != before+1 {
			t.Fatalf("%s: the cached board must be rebuilt", what)
		}
	}

	stays("the first point (still 0-0 in sets)", func() { live(`[]`, `[{"a":1,"b":0}]`) })
	stays("a point inside the set", func() { live(`[{"a":1,"b":0}]`, `[{"a":5,"b":3}]`) })
	drops("winning the set", func() { live(`[{"a":5,"b":3}]`, `[{"a":11,"b":3}]`) })
	stays("a point in the next set", func() { live(`[{"a":11,"b":3}]`, `[{"a":11,"b":3},{"a":2,"b":1}]`) })
}
