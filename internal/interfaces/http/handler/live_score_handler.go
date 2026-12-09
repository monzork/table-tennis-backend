package handler

import (
	"errors"
	"strconv"
	"strings"

	matchApp "table-tennis-backend/internal/application/match"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/interfaces/http/i18n"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type liveSet struct {
	A int `json:"a"`
	B int `json:"b"`
}

type liveState struct {
	Sets   []liveSet    `json:"sets"`
	Status event.Status `json:"status"`
	Winner string       `json:"winner"`
	Error  string       `json:"error,omitempty"`
}

func newLiveState(m *event.Match, errCode string) liveState {
	s := liveState{Sets: []liveSet{}, Status: m.Status, Winner: m.WinnerTeam, Error: errCode}
	for _, set := range m.Sets {
		s.Sets = append(s.Sets, liveSet{A: set.ScoreA, B: set.ScoreB})
	}
	return s
}

func toMatchSets(in []liveSet) []event.MatchSet {
	out := make([]event.MatchSet, len(in))
	for i, s := range in {
		out[i] = event.MatchSet{Number: i + 1, ScoreA: s.A, ScoreB: s.B}
	}
	return out
}

// ShowLiveScorePage renders the umpire's point-by-point scoreboard for a match.
// GET /score/:matchId/live
func (h *MatchHandler) ShowLiveScorePage(c *fiber.Ctx) error {
	matchID := c.Params("matchId")
	if _, err := uuid.Parse(matchID); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "Invalid match ID")
	}
	m, err := h.matchRepo.GetByID(c.Context(), matchID)
	if err != nil || m == nil {
		return fiber.NewError(fiber.StatusNotFound, "Match not found")
	}
	return h.renderLiveScorePage(c, m)
}

// ShowTableLiveScorePage is the same scoreboard for whatever match is being
// played on a table, so one printed QR code serves the table all day.
// GET /score/t/:tournamentId/table/:tableNumber/live
// GET /score/e/:eventId/table/:tableNumber/live
func (h *MatchHandler) ShowTableLiveScorePage(c *fiber.Ctx) error {
	tournamentID, eventID := c.Params("tournamentId"), c.Params("eventId")
	if _, err := uuid.Parse(tournamentID + eventID); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "Invalid event or tournament ID")
	}
	tableNumber, err := strconv.Atoi(c.Params("tableNumber"))
	if err != nil || tableNumber <= 0 {
		return fiber.NewError(fiber.StatusBadRequest, "Invalid table number")
	}
	m, err := h.matchRepo.GetInProgressMatchOnTable(c.Context(), tableNumber, eventID, tournamentID)
	if err != nil || m == nil {
		lang := getLang(c)
		return c.Render("public/table-no-match", fiber.Map{
			"TableNumber": tableNumber,
			"T":           i18n.PrecomputedMaps[lang],
			"Lang":        lang,
		})
	}
	return h.renderLiveScorePage(c, m)
}

func (h *MatchHandler) renderLiveScorePage(c *fiber.Ctx, m *event.Match) error {
	// A team tie has no points of its own; the existing form picks the rubber.
	if m.IsTeamTie() {
		return c.Redirect("/score/" + m.ID)
	}
	t, err := h.tournamentRepo.GetMeta(c.Context(), m.EventID)
	if err != nil {
		return fiber.NewError(fiber.StatusNotFound, "Event not found")
	}
	rule := t.GetEffectiveStageRule(m.Stage)
	lang := getLang(c)
	table := 0
	if m.TableNumber != nil {
		table = *m.TableNumber
	}
	return c.Render("public/live-score", fiber.Map{
		"MatchID": m.ID,
		"PlayerA": sideName(m.TeamA, "A"),
		"PlayerB": sideName(m.TeamB, "B"),
		"Table":   table,
		"Config": fiber.Map{
			"matchId":      m.ID,
			"bestOf":       rule.BestOf,
			"pointsToWin":  rule.PointsToWin,
			"pointsMargin": rule.PointsMargin,
			"state":        newLiveState(m, ""),
		},
		"T":    i18n.PrecomputedMaps[lang],
		"Lang": lang,
	})
}

func sideName(team []*player.Player, fallback string) string {
	names := make([]string, 0, len(team))
	for _, p := range team {
		names = append(names, p.FullName())
	}
	if len(names) == 0 {
		return fallback
	}
	return strings.Join(names, " / ")
}

// UpdateLiveScore saves the umpire's score and pushes it to viewers. Without
// "sets" it only returns the stored score. Like the other QR score pages it
// needs no PIN; a finished match can no longer be changed through it.
// POST /score/:matchId/live
func (h *MatchHandler) UpdateLiveScore(c *fiber.Ctx) error {
	var body struct {
		Base []liveSet  `json:"base"`
		Sets *[]liveSet `json:"sets"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "bad_request"})
	}
	matchID := c.Params("matchId")
	if _, err := uuid.Parse(matchID); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "bad_request"})
	}
	m, err := h.matchRepo.GetByID(c.Context(), matchID)
	if err != nil || m == nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "not_found"})
	}
	if body.Sets == nil {
		return c.JSON(newLiveState(m, ""))
	}

	updated, changed, err := h.updateScoreUC.ExecuteLive(c.Context(), matchID, toMatchSets(body.Base), toMatchSets(*body.Sets))
	switch {
	case errors.Is(err, matchApp.ErrScoreConflict):
		return c.Status(fiber.StatusConflict).JSON(newLiveState(updated, "conflict"))
	case errors.Is(err, matchApp.ErrMatchClosed):
		return c.Status(fiber.StatusConflict).JSON(newLiveState(updated, "closed"))
	case errors.Is(err, event.ErrInvalidLiveScore), errors.Is(err, matchApp.ErrTeamMatchup):
		return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"error": "invalid"})
	case err != nil:
		return ErrorHandler(err)
	}

	if changed {
		if id, err := uuid.Parse(matchID); err == nil {
			if model, err := h.matchRepo.GetState(c.Context(), id.String()); err == nil {
				model.Sets = updated.Sets // GetState omits them; the broadcast carries sets won
				// Same sets won as before: a card on the board looks the same.
				sameBoard := updated.Status == m.Status && updated.ScoreA() == m.ScoreA() && updated.ScoreB() == m.ScoreB()
				h.publishScoreUpdate(c, updated.EventID, matchID, false, sameBoard, model)
			}
		}
	}
	return c.JSON(newLiveState(updated, ""))
}
