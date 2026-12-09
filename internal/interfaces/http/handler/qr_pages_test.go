package handler_test

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

// The QR dialog and the sheets that print are built on the server, so the
// address a code holds (the table's while it has one) is decided in one place.
func TestQRPages(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	eventID, matchID := seedLiveMatch(t, db)

	get := func(path string) (int, string) {
		t.Helper()
		resp, err := app.Test(httptest.NewRequest("GET", path, nil), -1)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
	has := func(page string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(page, w) {
				t.Errorf("page lacks %q", w)
			}
		}
	}

	t.Run("a match on a table gives the table's code", func(t *testing.T) {
		code, page := get("/admin/qr?matchId=" + matchID + "&eventId=" + eventID + "&table=3")
		if code != 200 {
			t.Fatalf("status %d", code)
		}
		// Live by default; the address is the table's, so it outlives the match.
		has(page, "Ana Uno vs Bea Dos", "Mesa 3", "/score/e/"+eventID+"/table/3/live", `aria-pressed="true"`, "/admin/qr/print?", "data-copy=")
		if strings.Contains(page, "/score/"+matchID) {
			t.Error("a table's code must not name the match")
		}
		_, manual := get("/admin/qr?matchId=" + matchID + "&eventId=" + eventID + "&table=3&mode=manual")
		if !strings.Contains(manual, `table%2F3"`) || strings.Contains(manual, "table%2F3%2Flive") {
			t.Error("typed scores have no live suffix")
		}
	})

	t.Run("a table with no match, by tournament", func(t *testing.T) {
		_, page := get("/admin/qr?table=4&tournamentId=" + eventID)
		has(page, "Mesa 4", "/score/t/"+eventID+"/table/4/live")
	})

	t.Run("a match with no table gives the match's own code", func(t *testing.T) {
		_, page := get("/admin/qr?matchId=" + matchID)
		has(page, "/score/"+matchID+"/live")
	})

	t.Run("nothing to show a code for", func(t *testing.T) {
		if code, _ := get("/admin/qr"); code != 400 {
			t.Errorf("got %d", code)
		}
		if code, _ := get("/admin/qr/print?type=live"); code != 400 {
			t.Errorf("print with no target: got %d", code)
		}
	})

	t.Run("printing asks which codes first", func(t *testing.T) {
		code, page := get("/admin/qr/print?eventId=" + eventID + "&tables=1,2")
		if code != 200 {
			t.Fatalf("status %d", code)
		}
		has(page, "type=live", "type=manual", "type=both", "tables=1%2C2")
		if strings.Contains(page, "window.print()") {
			t.Error("the chooser must not print")
		}
	})

	t.Run("the sheet prints itself, in Spanish", func(t *testing.T) {
		_, page := get("/admin/qr/print?type=both&eventId=" + eventID + "&tables=1,2,x,0")
		has(page, "window.print()", "table%2F1%2Flive", `table%2F1"`, "table%2F2%2Flive", "Mesa", "En vivo · punto por punto", "Escribir sets")
		if got := strings.Count(page, `class="table-text"`); got != 2 {
			t.Errorf("one number page per valid table, got %d", got)
		}
		if strings.Contains(page, "qr-single") && strings.Count(page, "qr-single") > 1 {
			// "both" shows two codes per page, so neither is full size.
			t.Error("both codes should share a page")
		}
	})

	t.Run("a single code fills the page", func(t *testing.T) {
		_, page := get("/admin/qr/print?type=live&matchId=" + matchID + "&eventId=" + eventID + "&table=3")
		has(page, "qr-single", "table%2F3%2Flive")
		if strings.Contains(page, `table%2F3"`) {
			t.Error("live only")
		}
	})
}
