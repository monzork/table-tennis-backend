package handler_test

import (
	"context"
	"html"
	"io"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	tournamentDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"

	"github.com/google/uuid"
)

// An event with division chips used to fail mid-render and cut the page short.
func TestEventBoardRendersDivisionChips(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	ctx := context.Background()
	var players []*playerDomain.Player
	for _, name := range []string{"Ana", "Eva"} {
		p, _ := playerDomain.NewPlayer(uuid.New().String(), name, "Board", time.Now(), "F", "", "", "")
		if err := bunRepo.NewPlayerRepository(db).Save(ctx, p); err != nil {
			t.Fatalf("player: %v", err)
		}
		players = append(players, p)
	}
	e, _ := tournamentDomain.NewEvent(uuid.New().String(), "Chips", "singles", "round_robin", "open", "", time.Now(), time.Now(), nil, 2, players, false)
	if err := bunRepo.NewEventRepository(db).Save(ctx, e); err != nil {
		t.Fatalf("event: %v", err)
	}

	cookie := getSessionCookie(app)
	get := func(query string) string {
		req := httptest.NewRequest("GET", "/events/"+e.ID+"/board"+query, nil)
		req.Header.Set("Cookie", cookie)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}

	// The division's name depends on what other tests left in the shared database.
	chip := regexp.MustCompile(`name="div" value="([^"]+)"`).FindStringSubmatch(get(""))
	if chip == nil {
		t.Fatal("no division chip on the board")
	}
	body := get("?q=ana&div=" + url.QueryEscape(html.UnescapeString(chip[1])))
	for _, want := range []string{`value="` + chip[1] + `" class="hidden peer" checked`, `value="ana"`, `id="qr-modal"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page is missing %s", want)
		}
	}
}

// The board offers a tables view next to the columns, seats waiting matches on
// free tables, keeps walkovers in a menu and lists full names.
func TestEventBoardTablesViewAndMenus(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	ctx := context.Background()
	var players []*playerDomain.Player
	for _, name := range []string{"Ana", "Eva"} {
		p, _ := playerDomain.NewPlayer(uuid.New().String(), name, "Tiles", time.Now(), "F", "", "", "")
		if err := bunRepo.NewPlayerRepository(db).Save(ctx, p); err != nil {
			t.Fatalf("player: %v", err)
		}
		players = append(players, p)
	}
	e, _ := tournamentDomain.NewEvent(uuid.New().String(), "Tiles", "singles", "round_robin", "open", "", time.Now(), time.Now(), nil, 2, players, false)
	e.NumTables = 2
	if err := bunRepo.NewEventRepository(db).Save(ctx, e); err != nil {
		t.Fatalf("event: %v", err)
	}

	req := httptest.NewRequest("GET", "/events/"+e.ID+"/board", nil)
	req.Header.Set("Cookie", getSessionCookie(app))
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	body := string(b)
	for _, want := range []string{
		`data-board-view-btn="tables"`, `data-view="columns"`, // the view switch
		`class="seat-pick`, `Ana Tiles vs Eva Tiles`, // a free table offers the waiting match, named in full
		`class="board-menu`, `"walkover": "A"`, // walkovers sit in the menu
		`id="board-offline"`, // the connection banner
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page is missing %s", want)
		}
	}
}
