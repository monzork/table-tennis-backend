package handler_test

import (
	"context"
	"fmt"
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

	page := func(extraCookie string) string {
		req := httptest.NewRequest("GET", "/events/"+e.ID+"/board", nil)
		req.Header.Set("Cookie", getSessionCookie(app)+extraCookie)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	check := func(name, body string, want, notWant []string) {
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: page is missing %s", name, w)
			}
		}
		for _, w := range notWant {
			if strings.Contains(body, w) {
				t.Errorf("%s: page must not contain %s", name, w)
			}
		}
	}

	// Columns view (the default): one active view, shared dropdown lists, walkovers in a menu.
	columns := page("")
	if !strings.Contains(columns, "Ana Tiles vs Eva Tiles") && !strings.Contains(columns, "Eva Tiles vs Ana Tiles") {
		t.Error("the waiting match is named in full in the shared seat list")
	}
	check("columns", columns, []string{
		`data-board-view-btn="tables"`, `data-view="columns"`, // the view switch
		`<div data-col `, `data-sig="`, // scrolling columns, cheap change signature
		`data-fill="tables"`, `id="board-table-options"`, `id="board-seat-options"`, // dropdowns filled from shared lists
		`class="board-menu`, `"walkover": "A"`, // walkovers sit in the menu
		`id="board-offline"`, `id="board-skeleton"`, // the connection banner, the view-switch skeleton
		`name="v"`, `board-refresh from:body`, `hx-sync="this:queue last"`, // version token; a reload in flight finishes, then one more runs
		`hx-swap="innerMorph`,                                                    // a refresh morphs the board in place, which keeps every scroll position
		`hx-vals='{"view":"tables","v":""}'`, `hx-sync="#board-filters:replace"`, // a view button asks the server for its view
	}, []string{`class="seat-pick`, `class="proj-tile`, `score_updated from:body`})

	// Tables view, chosen by the board-view cookie: tiles only, no columns.
	tiles := page("; board-view=tables")
	check("tables", tiles, []string{`data-view="tables"`, `class="seat-pick`, `data-fill="seat"`, `class="proj-tile`, `id="board-seat-options"`},
		[]string{`<div data-col `, `data-fill="tables"`})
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
	// The move control posts by itself on change (htmx, no script), and the card's two sets-won
	// numbers and its score-modal button are marked for the live in-place update.
	for _, want := range []string{`hx-post="/matches/` + id[1] + `/table"`, `hx-trigger="change[this.value]"`, `name="tableNumber" data-fill="free-tables"`,
		`data-score class=`, `hx-target="#score-modal-body"`, `data-modal="score-modal"`} {
		if !strings.Contains(board, want) {
			t.Errorf("board is missing %s", want)
		}
	}
	if strings.Contains(board, "openScoreModal") || strings.Contains(board, "htmx.ajax('POST', '/matches/") {
		t.Error("the board uses htmx attributes, not inline script, for these controls")
	}
	for _, want := range []string{`data-card="` + id[1] + `-p"`, `<div data-col `, `proj-hide`} {
		if !strings.Contains(board, want) {
			t.Errorf("board is missing %s", want)
		}
	}
	// The server refuses a table held by any running match, in any event, and the
	// shared test database holds some, so move to the first offered table it accepts.
	if !strings.Contains(board, `data-fill="free-tables"`) {
		t.Error("the move control is filled from the shared table list")
	}
	sel := regexp.MustCompile(`(?s)id="board-table-options">(.*?)</template>`).FindString(board)
	var moved string
	for _, o := range regexp.MustCompile(`<option value="(\d+)">`).FindAllStringSubmatch(sel, -1) {
		if code, _ := do("POST", "/matches/"+id[1]+"/table", url.Values{"tableNumber": {o[1]}}); code == 200 {
			moved = o[1]
			break
		}
	}
	if moved == "" {
		t.Fatal("none of the offered tables was accepted")
	}
	_, board = do("GET", "/events/"+e.ID+"/board", nil)
	if !strings.Contains(board, `&table=`+moved) { // the card's QR button asks for that table's code
		t.Errorf("the match is now on table %s", moved)
	}
	if code, _ := do("POST", "/matches/"+id[1]+"/table", url.Values{"tableNumber": {"x"}}); code != 400 {
		t.Errorf("a bad table number is a 400, got %d", code)
	}
	if code, _ := do("POST", "/matches/"+id[1]+"/table", url.Values{"tableNumber": {moved}}); code != 200 {
		t.Errorf("moving to the table it already holds is allowed, got %d", code)
	}
}

// A long scheduled list shows its first cards with a "+N more" button, and all of
// them once "show all" is ticked.
func TestBoardScheduledShowMore(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	ctx := context.Background()
	var players []*playerDomain.Player
	for i := 0; i < 7; i++ { // 7 players round robin = 21 matches, one more than the board lists
		p, _ := playerDomain.NewPlayer(uuid.New().String(), fmt.Sprintf("Pl%d", i), "More", time.Now(), "F", "", "", "")
		if err := bunRepo.NewPlayerRepository(db).Save(ctx, p); err != nil {
			t.Fatalf("player: %v", err)
		}
		players = append(players, p)
	}
	e, _ := tournamentDomain.NewEvent(uuid.New().String(), "More", "singles", "round_robin", "open", "", time.Now(), time.Now(), nil, 2, players, false)
	if err := bunRepo.NewEventRepository(db).Save(ctx, e); err != nil {
		t.Fatalf("event: %v", err)
	}
	get := func(query string) string {
		req := httptest.NewRequest("GET", "/events/"+e.ID+"/board"+query, nil)
		req.Header.Set("Cookie", getSessionCookie(app))
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if body := get(""); !strings.Contains(body, `onclick="showAllBoard()"`) {
		t.Error("a limited scheduled column offers +N more")
	}
	if body := get("?all=1"); strings.Contains(body, `onclick="showAllBoard()"`) {
		t.Error("with show-all ticked there is nothing more to show")
	}
}

// The columns reload answers 204 when nothing on the board changed since the
// version the client holds, and the view cookie picks the tables view.
func TestBoardColumnsConditionalAndView(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	ctx := context.Background()
	var players []*playerDomain.Player
	for _, name := range []string{"Ana", "Eva"} {
		p, _ := playerDomain.NewPlayer(uuid.New().String(), name, "Cond", time.Now(), "F", "", "", "")
		if err := bunRepo.NewPlayerRepository(db).Save(ctx, p); err != nil {
			t.Fatalf("player: %v", err)
		}
		players = append(players, p)
	}
	e, _ := tournamentDomain.NewEvent(uuid.New().String(), "Cond", "singles", "round_robin", "open", "", time.Now(), time.Now(), nil, 2, players, false)
	e.NumTables = 2
	if err := bunRepo.NewEventRepository(db).Save(ctx, e); err != nil {
		t.Fatalf("event: %v", err)
	}
	cookie := getSessionCookie(app)
	get := func(query, extraCookie string) (int, string, string) {
		req := httptest.NewRequest("GET", "/events/"+e.ID+"/board/columns"+query, nil)
		req.Header.Set("Cookie", cookie+extraCookie)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header.Get("X-Board-Version")
	}

	code, body, version := get("", "")
	if code != 200 || version == "" || body == "" {
		t.Fatalf("first load: %d, version %q, body %q", code, version, body)
	}
	if code, body, _ := get("?v="+version, ""); code != 204 || body != "" {
		t.Errorf("an unchanged board is a 204 with no body, got %d with %d bytes", code, len(body))
	}
	if code, _, _ := get("?v=stale", ""); code != 200 {
		t.Errorf("a different version gets the board, got %d", code)
	}
	if _, tiles, _ := get("", "; board-view=tables"); !strings.Contains(tiles, `class="proj-tile`) {
		t.Error("the board-view cookie selects the tables view")
	}

	// A view button asks with ?view=: that view is rendered even over the cookie's, the
	// answer is never a 204, and the choice is remembered for the refreshes that follow.
	req := httptest.NewRequest("GET", "/events/"+e.ID+"/board/columns?view=tables&v="+version, nil)
	req.Header.Set("Cookie", cookie)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	tiles, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(tiles), `class="proj-tile`) {
		t.Errorf("?view=tables renders the tables view, got %d", resp.StatusCode)
	}
	remembered := false
	for _, ck := range resp.Cookies() {
		remembered = remembered || (ck.Name == "board-view" && ck.Value == "tables" && ck.MaxAge > 0)
	}
	if !remembered {
		t.Error("the chosen view is remembered in the board-view cookie")
	}
	if _, cols, _ := get("?view=columns", "; board-view=tables"); strings.Contains(cols, `class="proj-tile`) {
		t.Error("?view=columns wins over the cookie")
	}
}
