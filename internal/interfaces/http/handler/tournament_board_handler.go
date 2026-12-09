package handler

import (
	"crypto/sha1"
	"encoding/hex"
	"strconv"

	"github.com/gofiber/fiber/v2"
	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/tournament"
)

// boardFilter reads the search box and ticked filters of a board page.
func boardFilter(c *fiber.Ctx) tournament.BoardFilter {
	table, _ := strconv.Atoi(c.Query("table"))
	return tournament.BoardFilter{
		Query: c.Query("q"), Divisions: queryValues(c, "div"), Categories: queryValues(c, "cat"), Stages: queryValues(c, "stage"),
		Table: table, FreeOnly: c.Query("free") != "", ShowAll: c.Query("all") != "",
	}
}

// boardFilterData is what a board's filter form shows: every choice, and which are set.
func boardFilterData(f tournament.BoardFilter, divisions, categories, stages []string) fiber.Map {
	selected := func(values []string) map[string]bool {
		m := make(map[string]bool, len(values))
		for _, v := range values {
			m[v] = true
		}
		return m
	}
	return fiber.Map{
		"AllDivisions": divisions, "AllCategories": categories, "AllStages": stages,
		"QueryQ": f.Query, "SelectedDivs": selected(f.Divisions), "SelectedCats": selected(f.Categories), "SelectedStages": selected(f.Stages),
		"SelectedTable": f.Table, "FreeOnly": f.FreeOnly, "ShowAll": f.ShowAll,
	}
}

// boardView is the view the screen last chose, kept in a cookie so a reload
// renders only that one: "columns" (the default) or "tables".
func boardView(c *fiber.Ctx) string {
	if c.Cookies("board-view") == "tables" {
		return "tables"
	}
	return "columns"
}

// renderBoardColumns renders a board's columns with a version of what it shows.
// A screen that sends the version it already has (query v) is answered 204, which
// htmx does not swap, so an update that changed nothing visible costs it nothing.
func renderBoardColumns(c *fiber.Ctx, data fiber.Map) error {
	if err := c.Render("admin/partials/board-columns", data); err != nil {
		return err
	}
	sum := sha1.Sum(c.Response().Body())
	version := hex.EncodeToString(sum[:8])
	c.Set("X-Board-Version", version)
	if c.Query("v") == version {
		c.Response().ResetBody()
		c.Status(fiber.StatusNoContent)
	}
	return nil
}

func boardData(c *fiber.Ctx, b tournament.Board) fiber.Map {
	return merge(tMap(getLang(c)), fiber.Map{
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

func (h *TournamentHandler) AdminBoard(c *fiber.Ctx) error {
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

func (h *TournamentHandler) PublicTVDashboard(c *fiber.Ctx) error {
	b, err := h.getBoardUC.View(c.Context(), c.Params("id"), tournament.BoardFilter{})
	if err != nil {
		return ErrorHandler(err)
	}
	return c.Render("public/tournament-board", boardData(c, b))
}

func (h *TournamentHandler) BoardColumns(c *fiber.Ctx) error {
	b, err := h.getBoardUC.View(c.Context(), c.Params("id"), boardFilter(c))
	if err != nil {
		return c.SendString("<div class='text-red-400'>" + msg(c, "msg.board_error") + "</div>")
	}
	return renderBoardColumns(c, boardData(c, b))
}

func (h *TournamentHandler) TournamentHealth(c *fiber.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")
	t, err := h.getByID.Execute(c.Context(), id)
	if err != nil {
		return ErrorHandler(err)
	}

	return c.Render("admin/tournament-health", merge(tMap(lang), fiber.Map{
		"Tournament": t,
	}), "layouts/admin")
}

func (h *TournamentHandler) TournamentHealthMetrics(c *fiber.Ctx) error {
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

	return c.Render("admin/partials/tournament-health-metrics", merge(tMap(lang), fiber.Map{
		"Metrics":         metrics,
		"AvgMatchMinutes": avgMatchMinutes,
	}))
}
