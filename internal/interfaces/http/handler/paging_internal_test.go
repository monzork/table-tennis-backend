package handler

import (
	"net/http/httptest"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"

	"table-tennis-backend/internal/application/leaderboard"
	"table-tennis-backend/internal/domain/division"
)

func TestPageRankingRepeatsNoDivisionHeader(t *testing.T) {
	groups := []leaderboard.DivisionGroupView{
		{Division: &division.Division{Name: "First"}, Players: make([]leaderboard.RankedPlayer, pageSize+10)},
		{Division: &division.Division{Name: "Second"}, Players: make([]leaderboard.RankedPlayer, 5)},
	}
	app := web.New()
	app.Get("/r", func(c *web.Ctx) error {
		page, next := pageRanking(c, groups)
		if c.QueryInt("page") == 2 {
			// The rest of the first division, headerless, then the second.
			if len(page) != 2 || page[0].Division != nil || len(page[0].Players) != 10 || page[1].Division == nil || next != "" {
				t.Errorf("page 2: %+v next %q", page, next)
			}
		} else if len(page) != 1 || page[0].Division == nil || len(page[0].Players) != pageSize || next != "/r?page=2" {
			t.Errorf("page 1: %d groups, next %q", len(page), next)
		}
		return nil
	})
	for _, url := range []string{"/r", "/r?page=2"} {
		req := httptest.NewRequest("GET", url, nil)
		req.Header.Set("HX-Request", "true")
		if _, err := app.Test(req); err != nil {
			t.Fatal(err)
		}
	}
}
