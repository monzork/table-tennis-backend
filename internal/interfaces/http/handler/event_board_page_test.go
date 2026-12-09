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
	if !strings.Contains(body, "Ana Tiles vs Eva Tiles") && !strings.Contains(body, "Eva Tiles vs Ana Tiles") {
		t.Error("the waiting match is named in full")
	}
	for _, want := range []string{
		`data-board-view-btn="tables"`, `data-view="columns"`, // the view switch
		`class="seat-pick`,                     // a free table offers the waiting match
		`class="board-menu`, `"walkover": "A"`, // walkovers sit in the menu
		`id="board-offline"`, // the connection banner
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page is missing %s", want)
		}
	}
}

// A running match can move to another table, and the board shows the new
// controls: next-up, move, change keys and projector classes.
func TestBoardMoveTableAndNextUp(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	ctx := context.Background()
	var players []*playerDomain.Player
	for _, name := range []string{"Ana", "Eva", "Ida", "Uma"} {
		p, _ := playerDomain.NewPlayer(uuid.New().String(), name, "Moves", time.Now(), "F", "", "", "")
		if err := bunRepo.NewPlayerRepository(db).Save(ctx, p); err != nil {
			t.Fatalf("player: %v", err)
		}
		players = append(players, p)
	}
	e, _ := tournamentDomain.NewEvent(uuid.New().String(), "Moves", "singles", "round_robin", "open", "", time.Now(), time.Now(), nil, 2, players, false)
	e.NumTables = 40 // plenty, as earlier tests leave matches running on the first tables
	if err := bunRepo.NewEventRepository(db).Save(ctx, e); err != nil {
		t.Fatalf("event: %v", err)
	}
	cookie := getSessionCookie(app)
	do := func(method, path string, form url.Values) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		req.Header.Set("Cookie", cookie)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	_, board := do("GET", "/events/"+e.ID+"/board", nil)
	if !strings.Contains(board, "border-emerald-400/50") {
		t.Error("the first startable match is marked next up")
	}
	m := regexp.MustCompile(`/matches/nil/start\?tournamentId=[^&]+&(?:amp;)?p1Id=([^&]+)&(?:amp;)?p2Id=([^&]+)&(?:amp;)?stage=([a-z_0-9]+)`).FindStringSubmatch(board)
	if m == nil {
		t.Fatal("no startable match on the board")
	}
	if code, _ := do("POST", "/matches/nil/start?tournamentId="+e.ID+"&p1Id="+m[1]+"&p2Id="+m[2]+"&stage="+m[3], nil); code != 200 {
		t.Fatalf("start: %d", code)
	}

	_, board = do("GET", "/events/"+e.ID+"/board", nil)
	id := regexp.MustCompile(`/matches/([0-9a-f-]{36})/table`).FindStringSubmatch(board)
	if id == nil {
		t.Fatal("a running match has a move-table control")
	}
	for _, want := range []string{`data-card="` + id[1] + `-p"`, `proj-tile`, `proj-hide`} {
		if !strings.Contains(board, want) {
			t.Errorf("board is missing %s", want)
		}
	}
	// The server refuses a table held by any running match, in any event, and the
	// shared test database holds some, so move to the first offered table it accepts.
	sel := regexp.MustCompile(`(?s)/matches/` + id[1] + `/table.*?</select>`).FindString(board)
	var moved string
	for _, o := range regexp.MustCompile(`<option value="(\d+)"`).FindAllStringSubmatch(sel, -1) {
		if code, _ := do("POST", "/matches/"+id[1]+"/table", url.Values{"tableNumber": {o[1]}}); code == 200 {
			moved = o[1]
			break
		}
	}
	if moved == "" {
		t.Fatal("none of the offered tables was accepted")
	}
	_, board = do("GET", "/events/"+e.ID+"/board", nil)
	if !strings.Contains(board, `data-table-number="`+moved+`"`) {
		t.Errorf("the match is now on table %s", moved)
	}
	if code, _ := do("POST", "/matches/"+id[1]+"/table", url.Values{"tableNumber": {"x"}}); code != 400 {
		t.Errorf("a bad table number is a 400, got %d", code)
	}
	if code, _ := do("POST", "/matches/"+id[1]+"/table", url.Values{"tableNumber": {moved}}); code != 200 {
		t.Errorf("moving to the table it already holds is allowed, got %d", code)
	}
}
