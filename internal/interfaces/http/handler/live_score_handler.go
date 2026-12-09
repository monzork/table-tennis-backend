package handler

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"

	matchApp "table-tennis-backend/internal/application/match"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/interfaces/http/i18n"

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
func (h *MatchHandler) ShowLiveScorePage(c *web.Ctx) error {
	matchID := c.Params("matchId")
	if _, err := uuid.Parse(matchID); err != nil {
		return web.NewError(web.StatusBadRequest, "Invalid match ID")
	}
	m, err := h.matchRepo.GetByID(c.Context(), matchID)
	if err != nil || m == nil {
		return web.NewError(web.StatusNotFound, "Match not found")
	}
	return h.renderLiveScorePage(c, m, "/score/"+m.ID+"/live")
}

// ShowTableLiveScorePage is the same scoreboard for whatever match is being
// played on a table, so one printed QR code serves the table all day.
// GET /score/t/:tournamentId/table/:tableNumber/live
// GET /score/e/:eventId/table/:tableNumber/live
func (h *MatchHandler) ShowTableLiveScorePage(c *web.Ctx) error {
	table, err := liveTable(c)
	if err != nil {
		return err
	}
	m, err := h.matchRepo.GetInProgressMatchOnTable(c.Context(), table.number, table.eventID, table.tournamentID)
	if err != nil || m == nil {
		lang := getLang(c)
		return c.Render("public/table-no-match", web.Map{
			"TableNumber": table.number,
			"T":           i18n.PrecomputedMaps[lang],
			"Lang":        lang,
		})
	}
	return h.renderLiveScorePage(c, m, table.liveURL())
}

// liveTarget is a table named by its event (or tournament) and number: what a
// table's QR code holds, so it keeps working from one match to the next.
type liveTarget struct {
	eventID, tournamentID string
	number                int
}

func liveTable(c *web.Ctx) (liveTarget, error) {
	t := liveTarget{tournamentID: c.Params("tournamentId"), eventID: c.Params("eventId")}
	if _, err := uuid.Parse(t.tournamentID + t.eventID); err != nil {
		return t, web.NewError(web.StatusBadRequest, "Invalid event or tournament ID")
	}
	var err error
	if t.number, err = strconv.Atoi(c.Params("tableNumber")); err != nil || t.number <= 0 {
		return t, web.NewError(web.StatusBadRequest, "Invalid table number")
	}
	return t, nil
}

// liveURL is where this table's scoreboard page lives, and takes its updates.
func (t liveTarget) liveURL() string {
	if t.eventID != "" {
		return "/score/e/" + t.eventID + "/table/" + strconv.Itoa(t.number) + "/live"
	}
	return "/score/t/" + t.tournamentID + "/table/" + strconv.Itoa(t.number) + "/live"
}

// renderLiveScorePage shows the scoreboard; postURL is where its points are sent.
func (h *MatchHandler) renderLiveScorePage(c *web.Ctx, m *event.Match, postURL string) error {
	// A team tie has no points of its own; the existing form picks the rubber.
	if m.IsTeamTie() {
		return c.Redirect("/score/" + m.ID)
	}
	t, err := h.tournamentRepo.GetMeta(c.Context(), m.EventID)
	if err != nil {
		return web.NewError(web.StatusNotFound, "Event not found")
	}
	rule := t.GetEffectiveStageRule(m.Stage)
	lang := getLang(c)
	table := 0
	if m.TableNumber != nil {
		table = *m.TableNumber
	}
	return c.Render("public/live-score", web.Map{
		"MatchID": m.ID,
		"PlayerA": sideName(m.TeamA, "A"),
		"PlayerB": sideName(m.TeamB, "B"),
		"Table":   table,
		"Config": web.Map{
			"matchId":      m.ID,
			"postUrl":      postURL,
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

// liveBody is what the scoreboard sends: the score it last had confirmed, the
// score it now shows (absent for a plain refresh) and, on a table's page, the
// match it is showing.
type liveBody struct {
	MatchID string     `json:"matchId"`
	Base    []liveSet  `json:"base"`
	Sets    *[]liveSet `json:"sets"`
}

// UpdateLiveScore saves the umpire's score and pushes it to viewers. Without
// "sets" it only returns the stored score. Like the other QR score pages it
// needs no PIN; a finished match can no longer be changed through it.
// POST /score/:matchId/live
func (h *MatchHandler) UpdateLiveScore(c *web.Ctx) error {
	var body liveBody
	if err := c.BodyParser(&body); err != nil {
		return c.Status(web.StatusBadRequest).JSON(web.Map{"error": "bad_request"})
	}
	matchID := c.Params("matchId")
	if _, err := uuid.Parse(matchID); err != nil {
		return c.Status(web.StatusBadRequest).JSON(web.Map{"error": "bad_request"})
	}
	m, err := h.matchRepo.GetByID(c.Context(), matchID)
	if err != nil || m == nil {
		return c.Status(web.StatusNotFound).JSON(web.Map{"error": "not_found"})
	}
	return h.saveLiveScore(c, m, body)
}

// UpdateTableLiveScore is the same for the scoreboard opened from a table's QR
// code: the match is whichever one is being played on that table now, found by
// event and table number rather than by id. A scoreboard that still shows an
// earlier match is told so ("moved") and reloads onto the new one; one whose
// match has just finished and left the table keeps getting that match's result.
// POST /score/t/:tournamentId/table/:tableNumber/live
// POST /score/e/:eventId/table/:tableNumber/live
func (h *MatchHandler) UpdateTableLiveScore(c *web.Ctx) error {
	table, err := liveTable(c)
	if err != nil {
		return c.Status(web.StatusBadRequest).JSON(web.Map{"error": "bad_request"})
	}
	var body liveBody
	if err := c.BodyParser(&body); err != nil {
		return c.Status(web.StatusBadRequest).JSON(web.Map{"error": "bad_request"})
	}
	m, err := h.matchRepo.GetInProgressMatchOnTable(c.Context(), table.number, table.eventID, table.tournamentID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ErrorHandler(err)
	}
	if m == nil || (body.MatchID != "" && body.MatchID != m.ID) {
		if m != nil {
			return c.Status(web.StatusConflict).JSON(web.Map{"error": "moved"})
		}
		// Nothing is playing there any more: the page's own match is the one to answer for.
		if _, err := uuid.Parse(body.MatchID); err != nil {
			return c.Status(web.StatusNotFound).JSON(web.Map{"error": "not_found"})
		}
		if m, err = h.matchRepo.GetByID(c.Context(), body.MatchID); err != nil || m == nil {
			return c.Status(web.StatusNotFound).JSON(web.Map{"error": "not_found"})
		}
	}
	return h.saveLiveScore(c, m, body)
}

// saveLiveScore stores the score a scoreboard sent for the match m and tells the viewers.
func (h *MatchHandler) saveLiveScore(c *web.Ctx, m *event.Match, body liveBody) error {
	matchID := m.ID
	if body.Sets == nil {
		return c.JSON(newLiveState(m, ""))
	}

	updated, changed, err := h.updateScoreUC.ExecuteLive(c.Context(), matchID, toMatchSets(body.Base), toMatchSets(*body.Sets))
	switch {
	case errors.Is(err, matchApp.ErrScoreConflict):
		return c.Status(web.StatusConflict).JSON(newLiveState(updated, "conflict"))
	case errors.Is(err, matchApp.ErrMatchClosed):
		return c.Status(web.StatusConflict).JSON(newLiveState(updated, "closed"))
	case errors.Is(err, event.ErrInvalidLiveScore), errors.Is(err, matchApp.ErrTeamMatchup):
		return c.Status(web.StatusUnprocessableEntity).JSON(web.Map{"error": "invalid"})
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
