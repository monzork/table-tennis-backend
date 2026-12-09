package handler

import (
	"crypto/sha1"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"

	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/tournament"
)

// boardFilter reads the search box and ticked filters of a board page.
func boardFilter(c *web.Ctx) tournament.BoardFilter {
	table, _ := strconv.Atoi(c.Query("table"))
	return tournament.BoardFilter{
		Query: c.Query("q"), Divisions: queryValues(c, "div"), Categories: queryValues(c, "cat"), Stages: queryValues(c, "stage"),
		Table: table, FreeOnly: c.Query("free") != "", ShowAll: c.Query("all") != "",
	}
}

// boardFilterData is what a board's filter form shows: every choice, and which are set.
func boardFilterData(f tournament.BoardFilter, divisions, categories, stages []string) web.Map {
	selected := func(values []string) map[string]bool {
		m := make(map[string]bool, len(values))
		for _, v := range values {
			m[v] = true
		}
		return m
	}
	return web.Map{
		"AllDivisions": divisions, "AllCategories": categories, "AllStages": stages,
		"QueryQ": f.Query, "SelectedDivs": selected(f.Divisions), "SelectedCats": selected(f.Categories), "SelectedStages": selected(f.Stages),
		"SelectedTable": f.Table, "FreeOnly": f.FreeOnly, "ShowAll": f.ShowAll,
	}
}

// boardView is the view to render: the one a view button just asked for (query
// view), else the one the screen last chose, kept in a cookie so a reload renders
// only that one: "columns" (the default) or "tables".
func boardView(c *web.Ctx) string {
	switch asked := c.Query("view"); {
	case asked == "tables" || asked == "columns":
		return asked
	case c.Cookies("board-view") == "tables":
		return "tables"
	}
	return "columns"
}

// boardPage is a rendered board and the version of what it shows.
type boardPage struct {
	body    []byte
	version string
}

// renderedBoards lets the screens watching one board share a single render: the
// same events that drop a built board (a broadcast on its room) drop these too.
var renderedBoards = event.NewBoardCache[boardPage]()

// boardPageKey names one rendering of a board: its id, then everything that
// changes the HTML. The client's own version (v) is left out, being the point
// of the comparison. "" when the filter has free text, which would make an
// unbounded number of variants.
func boardPageKey(c *web.Ctx, id string) string {
	if c.Query("q") != "" {
		return ""
	}
	var args []string
	for k, v := range c.Request().URI().QueryArgs().All() {
		if string(k) != "v" && string(k) != "view" {
			args = append(args, string(k)+"="+string(v))
		}
	}
	sort.Strings(args)
	return id + "|" + getLang(c) + "|" + boardView(c) + "|" + strings.Join(args, "&")
}

// renderBoardColumns serves a board's columns with a version of what they show.
// build loads the board's data and runs only when no fresh render is shared.
// A screen that sends the version it already has (query v) is answered 204, which
// htmx does not swap, so an update that changed nothing visible costs it nothing.
func renderBoardColumns(c *web.Ctx, id string, build func() (web.Map, error)) error {
	render := func() (boardPage, error) {
		data, err := build()
		if err != nil {
			return boardPage{}, err
		}
		body, err := c.RenderBytes("admin/partials/board-columns", data)
		if err != nil {
			return boardPage{}, err
		}
		sum := sha1.Sum(body)
		return boardPage{body: body, version: hex.EncodeToString(sum[:8])}, nil
	}
	var page boardPage
	var err error
	if key := boardPageKey(c, id); key != "" {
		page, err = renderedBoards.Get(key, render)
	} else {
		page, err = render()
	}
	if err != nil {
		return err
	}
	if c.Query("view") != "" {
		c.Cookie(&web.Cookie{Name: "board-view", Value: boardView(c), MaxAge: 365 * 24 * 3600, SameSite: "Lax"})
	}
	c.Set(web.HeaderContentType, web.MIMETextHTMLCharsetUTF8)
	c.Set("X-Board-Version", page.version)
	if c.Query("v") == page.version {
		return c.SendStatus(web.StatusNoContent)
	}
	return c.Send(page.body)
}

func boardData(c *web.Ctx, b tournament.Board) web.Map {
	return merge(tMap(getLang(c)), web.Map{
		"Tournament": b.Tournament,
		"View":       boardView(c),
		// Columns of a tournament board span its events and show which one each belongs to.
		"Multi":          true,
		"ParentID":       b.Tournament.ID,
		"EventID":        "",
		"Scheduled":      b.Scheduled,
		"ScheduledAll":   b.ScheduledAll,
		"ScheduledTotal": b.ScheduledTotal,
		"InProgress":     b.InProgress,
		"Finished":       b.Finished,
		"FinishedTotal":  b.FinishedTotal,
		"Tables":         b.Tables,
		"NextTable":      event.FirstFreeTable(b.Tables),
	})
}

func (h *TournamentHandler) AdminBoard(c *web.Ctx) error {
	filter := boardFilter(c)
	b, err := h.getBoardUC.View(c.Context(), c.Params("id"), filter)
	if err != nil {
		return ErrorHandler(err)
	}
	return c.Render("admin/tournament-board", merge(boardData(c, b), boardFilterData(filter, b.Divisions, b.Categories, b.Stages)), "layouts/admin")
}

func ptrOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (h *TournamentHandler) PublicTVDashboard(c *web.Ctx) error {
	b, err := h.getBoardUC.View(c.Context(), c.Params("id"), tournament.BoardFilter{})
	if err != nil {
		return ErrorHandler(err)
	}
	return c.Render("public/tournament-board", boardData(c, b))
}

func (h *TournamentHandler) BoardColumns(c *web.Ctx) error {
	err := renderBoardColumns(c, c.Params("id"), func() (web.Map, error) {
		b, err := h.getBoardUC.View(c.Context(), c.Params("id"), boardFilter(c))
		if err != nil {
			return nil, err
		}
		return boardData(c, b), nil
	})
	if err != nil {
		return c.SendString("<div class='text-red-400'>" + msg(c, "msg.board_error") + "</div>")
	}
	return nil
}

func (h *TournamentHandler) TournamentHealth(c *web.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")
	t, err := h.getByID.Execute(c.Context(), id)
	if err != nil {
		return ErrorHandler(err)
	}

	return c.Render("admin/tournament-health", merge(tMap(lang), web.Map{
		"Tournament": t,
	}), "layouts/admin")
}

func (h *TournamentHandler) TournamentHealthMetrics(c *web.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")
	t, err := h.getByID.Execute(c.Context(), id)
	if err != nil {
		return ErrorHandler(err)
	}

	metrics := t.Metrics()
	avgMatchMinutes := 0
	if metrics != nil {
		avgMatchMinutes = metrics.AverageMatchDurationSeconds / 60
	}

	return c.Render("admin/partials/tournament-health-metrics", merge(tMap(lang), web.Map{
		"Metrics":         metrics,
		"AvgMatchMinutes": avgMatchMinutes,
	}))
}
