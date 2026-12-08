package handler

import (
	"github.com/gofiber/fiber/v2"
	"table-tennis-backend/internal/application/tournament"
)

// boardFilter reads the search box and ticked filters of a board page.
func boardFilter(c *fiber.Ctx) tournament.BoardFilter {
	return tournament.BoardFilter{Query: c.Query("q"), Divisions: queryValues(c, "div"), Categories: queryValues(c, "cat")}
}

func boardData(lang string, b tournament.Board) fiber.Map {
	return merge(tMap(lang), fiber.Map{
		"Tournament": b.Tournament,
		"Scheduled":  b.Scheduled,
		"InProgress": b.InProgress,
		"Finished":   b.Finished,
		"Tables":     b.Tables,
	})
}

func (h *TournamentHandler) AdminBoard(c *fiber.Ctx) error {
	filter := boardFilter(c)
	b, err := h.getBoardUC.View(c.Context(), c.Params("id"), filter)
	if err != nil {
		return ErrorHandler(err)
	}
	selected := func(values []string) map[string]bool {
		m := make(map[string]bool, len(values))
		for _, v := range values {
			m[v] = true
		}
		return m
	}
	return c.Render("admin/tournament-board", merge(boardData(getLang(c), b), fiber.Map{
		"AllDivisions":  b.Divisions,
		"AllCategories": b.Categories,
		"QueryQ":        filter.Query,
		"SelectedDivs":  selected(filter.Divisions),
		"SelectedCats":  selected(filter.Categories),
	}), "layouts/admin")
}

func (h *TournamentHandler) PublicTVDashboard(c *fiber.Ctx) error {
	b, err := h.getBoardUC.View(c.Context(), c.Params("id"), tournament.BoardFilter{})
	if err != nil {
		return ErrorHandler(err)
	}
	return c.Render("public/tournament-board", boardData(getLang(c), b))
}

func (h *TournamentHandler) BoardColumns(c *fiber.Ctx) error {
	b, err := h.getBoardUC.View(c.Context(), c.Params("id"), boardFilter(c))
	if err != nil {
		return c.SendString("<div class='text-red-400'>" + msg(c, "msg.board_error") + "</div>")
	}
	return c.Render("admin/partials/tournament-board-columns", boardData(getLang(c), b))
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
