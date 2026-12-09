package handler

import (
	"net/url"
	"strconv"
	"table-tennis-backend/internal/interfaces/http/web"

	"table-tennis-backend/internal/application/leaderboard"
)

// Long lists are sent a page at a time: the last row of a page fetches the next
// one when it scrolls into view (partials/load-more).
const pageSize = 50

// pageOf returns the rows of the requested page and the address of the next one
// at path, empty on the last. Only htmx asks for later pages, so opening such an
// address directly shows the start of the list.
func pageOf[T any](c *web.Ctx, path string, rows []T) ([]T, string) {
	page := 1
	if c.Get("HX-Request") == "true" {
		page = max(c.QueryInt("page", 1), 1)
	}
	from := min((page-1)*pageSize, len(rows))
	to := min(from+pageSize, len(rows))
	if to == len(rows) {
		return rows[from:to], ""
	}
	query, _ := url.ParseQuery(string(c.Request().URI().QueryString()))
	query.Set("page", strconv.Itoa(page+1))
	return rows[from:to], path + "?" + query.Encode()
}

// pageRanking is pageOf across the players of a grouped ranking. A division that
// continues from the previous page does not repeat its header.
func pageRanking(c *web.Ctx, groups []leaderboard.DivisionGroupView) ([]leaderboard.DivisionGroupView, string) {
	type position struct{ group, player int }
	var all []position
	for g := range groups {
		for p := range groups[g].Players {
			all = append(all, position{g, p})
		}
	}
	shown, next := pageOf(c, c.Path(), all)

	var out []leaderboard.DivisionGroupView
	for _, at := range shown {
		if at.player == 0 || len(out) == 0 {
			view := leaderboard.DivisionGroupView{Division: groups[at.group].Division}
			if at.player > 0 {
				view.Division = nil
			}
			out = append(out, view)
		}
		last := &out[len(out)-1]
		last.Players = append(last.Players, groups[at.group].Players[at.player])
	}
	return out, next
}
