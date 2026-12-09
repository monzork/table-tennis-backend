package handler_test

import (
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
)

func (s *sim) get(path string) (code int, version, body string) {
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("Cookie", s.cookie)
	resp, err := s.app.Test(req, -1)
	if err != nil {
		s.t.Fatalf("GET %s: %v", path, err)
	}
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("X-Board-Version"), string(b)
}

// The columns are rendered once and shared; a change announced on the board's
// room drops that render, and a screen that already has the current version
// is answered 204 without a body.
func TestBoardColumnsRenderIsSharedAndInvalidated(t *testing.T) {
	s := newSim(t)
	e := s.create(scenarios()[3])
	path := "/events/" + e.ID + "/board/columns"

	code, v1, body1 := s.get(path)
	if code != 200 || v1 == "" || body1 == "" {
		t.Fatalf("first render: %d %q (%d bytes)", code, v1, len(body1))
	}
	if _, v, body := s.get(path); v != v1 || body != body1 {
		t.Fatal("the same board is served again unchanged")
	}
	if code, v, body := s.get(path + "?v=" + v1); code != 204 || v != v1 || body != "" {
		t.Fatalf("a screen holding the current version gets 204 and no body, got %d %q", code, body)
	}
	if code, _, body := s.get(path + "?v=stale"); code != 200 || body != body1 {
		t.Fatalf("a screen holding another version gets the board, got %d", code)
	}

	// Another filter is another render.
	_, _, filtered := s.get(path + "?q=zzz-nobody")
	if filtered == body1 {
		t.Fatal("a search that matches nothing must not be served the unfiltered board")
	}

	// Starting a match announces on the room, which drops the shared render.
	m := regexp.MustCompile(`/matches/nil/start\?tournamentId=[^&]+&(?:amp;)?p1Id=([^&]+)&(?:amp;)?p2Id=([^&]+)&(?:amp;)?stage=([a-z_0-9]+)`).FindStringSubmatch(body1)
	if m == nil {
		t.Fatal("no startable match on the board")
	}
	if code, _ := s.do("POST", "/matches/nil/start?tournamentId="+e.ID+"&p1Id="+m[1]+"&p2Id="+m[2]+"&stage="+m[3], url.Values{}); code != 200 {
		t.Fatalf("start: %d", code)
	}
	if _, v, body := s.get(path); v == v1 || body == body1 {
		t.Fatal("a started match must show on the next render, not wait for the cache to expire")
	}
}

// The QR score pages are light: no third-party font round trip, and their CSS
// and fonts are served as static files.
func TestScorePagesUseLocalAssets(t *testing.T) {
	s := newSim(t)
	e := s.create(scenarios()[3])
	for _, path := range []string{"/public/score/table/9/event/" + e.ID} { // no match on the table
		code, _, body := s.get(path)
		if code != 200 || strings.Contains(body, "fonts.googleapis.com") || !strings.Contains(body, "/static/fonts/score-fonts.css") {
			t.Fatalf("%s: %d, must use the local fonts", path, code)
		}
	}
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	_, matchID := seedLiveMatch(t, db)
	req := httptest.NewRequest("GET", "/public/score/"+matchID, nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	page := string(raw)
	if resp.StatusCode != 200 || strings.Contains(page, "fonts.googleapis.com") || strings.Contains(page, "<style>") {
		t.Fatalf("the match page keeps its CSS and fonts out of the document, status %d", resp.StatusCode)
	}
	for _, asset := range []string{"/static/css/score-page.css", "/static/fonts/score-fonts.css"} {
		if !strings.Contains(page, asset) {
			t.Fatalf("the match page links %s", asset)
		}
		if _, err := os.Stat("../../../../" + strings.TrimPrefix(asset, "/")); err != nil {
			t.Fatalf("%s must exist: %v", asset, err)
		}
	}
	fonts, err := os.ReadFile("../../../../static/fonts/score-fonts.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range regexp.MustCompile(`url\((/static/fonts/[^)]+)\)`).FindAllStringSubmatch(string(fonts), -1) {
		if _, err := os.Stat("../../../.." + f[1]); err != nil {
			t.Fatalf("font file %s must exist: %v", f[1], err)
		}
	}
}
