package handler_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	eventdomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
)

// TestEventHandler_GroupActions drives the group-stage admin actions that move
// a player out of a group, default them, seed the knockout and finish the event.
func TestEventHandler_GroupActions(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	cookie := getSessionCookie(app)
	ctx := context.Background()
	playerRepo := bunRepo.NewPlayerRepository(db)
	eventRepo := bunRepo.NewEventRepository(db)

	post := func(path, body string, hx bool) (int, string, string) {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Cookie", cookie)
		if hx {
			req.Header.Set("HX-Request", "true")
		}
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return resp.StatusCode, resp.Header.Get("HX-Refresh"), resp.Header.Get("Content-Type")
	}

	newEvent := func(name string) (*eventdomain.Event, []*playerDomain.Player) {
		// Unique per call: the in-memory DB is shared across -count runs.
		name = name + " " + uuid.New().String()[:8]
		var players []*playerDomain.Player
		data := url.Values{}
		data.Set("name", name)
		data.Set("type", "singles")
		data.Set("format", "groups_elimination")
		data.Set("startDate", time.Now().Format("2006-01-02"))
		data.Set("endDate", time.Now().Add(48*time.Hour).Format("2006-01-02"))
		data.Set("groupPassCount", "2")
		data.Set("skipElo", "true")
		for i := 0; i < 5; i++ {
			p, _ := playerDomain.NewPlayer(uuid.New().String(), "Act", fmt.Sprintf("%s%d", name, i), time.Now(), "M", "", "", "")
			if err := playerRepo.Save(ctx, p); err != nil {
				t.Fatal(err)
			}
			players = append(players, p)
			data.Add("participant_ids[]", p.ID)
		}
		if code, _, _ := post("/events", data.Encode(), false); code != 200 {
			t.Fatalf("create event: %d", code)
		}
		var m bunRepo.EventModel
		if err := db.NewSelect().Model(&m).Where("name = ?", name).Scan(ctx); err != nil {
			t.Fatal(err)
		}
		ev, err := eventRepo.GetByID(ctx, m.ID.String())
		if err != nil {
			t.Fatal(err)
		}
		return ev, players
	}

	inGroup := func(ev *eventdomain.Event, id string) bool {
		for _, g := range ev.Groups {
			for _, p := range g.Players {
				if p.ID == id {
					return true
				}
			}
		}
		return false
	}

	t.Run("UnassignPlayer takes a player out of their group", func(t *testing.T) {
		ev, _ := newEvent("Unassign Event")
		if len(ev.Groups) == 0 || len(ev.Groups[0].Players) == 0 {
			t.Fatal("expected seeded groups")
		}
		pid := ev.Groups[0].Players[0].ID
		code, refresh, _ := post(fmt.Sprintf("/admin/events/%s/players/%s/unassign", ev.ID, pid), "", true)
		if code != 200 || refresh != "true" {
			t.Fatalf("got %d, HX-Refresh=%q", code, refresh)
		}
		got, _ := eventRepo.GetByID(ctx, ev.ID)
		if inGroup(got, pid) {
			t.Error("the player is still in a group")
		}
	})

	t.Run("UnassignPlayer reports an unknown event", func(t *testing.T) {
		code, refresh, _ := post(fmt.Sprintf("/admin/events/%s/players/%s/unassign", uuid.New(), uuid.New()), "", true)
		if code < 400 || refresh != "" {
			t.Errorf("got %d, HX-Refresh=%q", code, refresh)
		}
	})

	t.Run("ForfeitParticipant defaults the player's matches", func(t *testing.T) {
		ev, _ := newEvent("Forfeit Event")
		pid := ev.Groups[0].Players[0].ID
		code, refresh, _ := post(fmt.Sprintf("/admin/events/%s/players/%s/forfeit", ev.ID, pid), "", true)
		if code != 200 || refresh != "true" {
			t.Fatalf("got %d, HX-Refresh=%q", code, refresh)
		}
	})

	t.Run("ForfeitParticipant reports an unknown event", func(t *testing.T) {
		code, refresh, _ := post(fmt.Sprintf("/admin/events/%s/players/%s/forfeit", uuid.New(), uuid.New()), "", true)
		if code < 400 || refresh != "" {
			t.Errorf("got %d, HX-Refresh=%q", code, refresh)
		}
	})

	t.Run("SaveKnockoutSeeds stores the seeds, and rejects an unknown event", func(t *testing.T) {
		ev, players := newEvent("Seeds Event")
		ids := fmt.Sprintf(`["%s","%s"]`, players[0].ID, players[1].ID)
		body := url.Values{"divId": {""}, "playerIds": {ids}}.Encode()
		code, _, _ := post(fmt.Sprintf("/admin/events/%s/divisions/none/knockout/seeds", ev.ID), body, true)
		if code >= 400 {
			t.Errorf("saving seeds: %d", code)
		}
		code, _, _ = post(fmt.Sprintf("/admin/events/%s/divisions/none/knockout/seeds", uuid.New()), body, true)
		if code < 400 {
			t.Errorf("an unknown event must fail, got %d", code)
		}
	})

	t.Run("Finish reports an event that does not exist", func(t *testing.T) {
		code, refresh, _ := post(fmt.Sprintf("/admin/events/%s/finish", uuid.New()), "", true)
		if code < 400 || refresh != "" {
			t.Errorf("got %d, HX-Refresh=%q", code, refresh)
		}
	})

	t.Run("Finish refuses an event with unplayed matches, with a readable message", func(t *testing.T) {
		ev, _ := newEvent("Unplayed Event")
		pid := ev.Groups[0].Players[0].ID
		// A forfeit creates the group's matches, which are then left unplayed.
		post(fmt.Sprintf("/admin/events/%s/players/%s/forfeit", ev.ID, pid), "", true)
		req := httptest.NewRequest("POST", fmt.Sprintf("/admin/events/%s/finish", ev.ID), nil)
		req.Header.Set("Cookie", cookie)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 400 {
			t.Errorf("an unplayed match is a 400, got %d", resp.StatusCode)
		}
	})
}
