package handler

import (
	"strconv"

	"table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/infrastructure/persistence/bun"
	"table-tennis-backend/internal/interfaces/http/i18n"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// ShowMatchScorePage renders the standalone public score page for a match.
// Accessed via /score/:matchId (shareable QR-code URL).
// Renders the score form directly without requiring a PIN.
func (h *MatchHandler) ShowMatchScorePage(c *fiber.Ctx) error {
	matchIDStr := c.Params("matchId")
	if matchIDStr == "" {
		matchIDStr = c.Params("id")
	}
	mUUID, err := uuid.Parse(matchIDStr)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "Invalid match ID")
	}
	m, err := h.matchRepo.GetModelByID(c.Context(), mUUID)
	if err != nil {
		return fiber.NewError(fiber.StatusNotFound, "Match not found")
	}

	// Load player names
	playerAName, playerBName := "Player A", "Player B"
	if p, err := h.playerRepo.GetById(c.Context(), m.TeamAPlayer1ID.String()); err == nil {
		playerAName = p.FullName()
	}
	if p, err := h.playerRepo.GetById(c.Context(), m.TeamBPlayer1ID.String()); err == nil {
		playerBName = p.FullName()
	}

	lang := getLang(c)
	tMap := i18n.PrecomputedMaps[lang]

	// Load full match data for score form
	t, _ := h.tournamentRepo.GetMeta(c.Context(), m.EventID.String())
	bestOf := 5
	if t != nil {
		bestOf = t.GetEffectiveStageRule(m.Stage).BestOf
	}

	type setVM struct {
		Number int
		ScoreA interface{}
		ScoreB interface{}
	}
	var sets []setVM
	existingScores := make(map[int]bun.MatchSetModel)
	if s, err := h.matchRepo.GetSets(c.Context(), matchIDStr); err == nil {
		for _, sm := range s {
			existingScores[sm.SetNumber] = sm
		}
	}
	for i := 1; i <= bestOf; i++ {
		valA, valB := interface{}(""), interface{}("")
		if sm, ok := existingScores[i]; ok {
			valA = sm.ScoreA
			valB = sm.ScoreB
		}
		sets = append(sets, setVM{Number: i, ScoreA: valA, ScoreB: valB})
	}

	eventID := ""
	if t != nil {
		eventID = t.ID
	}

	return c.Render("public/match-score-page", fiber.Map{
		"MatchID":     matchIDStr,
		"EventID":     eventID,
		"Stage":       m.Stage,
		"BestOf":      bestOf,
		"PlayerA":     playerAName,
		"PlayerB":     playerBName,
		"Sets":        sets,
		"P1Id":        m.TeamAPlayer1ID.String(),
		"P2Id":        m.TeamBPlayer1ID.String(),
		"IsDoubles":   m.MatchType == "doubles",
		"TableNumber": m.TableNumber,
		"T":           tMap,
		"Lang":        lang,
	})
}

// ShowTableScorePage renders the standalone public score page for a table.
// Accessed via /score/table/:tableNumber (shareable table QR-code URL).
// If an active match (in_progress) is found on the table, it renders the score form directly.
// Otherwise, it renders the table-no-match page.
func (h *MatchHandler) ShowTableScorePage(c *fiber.Ctx) error {
	tournamentIDStr := c.Params("tournamentId")
	eventIDStr := c.Params("eventId")

	if tournamentIDStr != "" {
		if _, err := uuid.Parse(tournamentIDStr); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, "Invalid event ID")
		}
	} else if eventIDStr != "" {
		if _, err := uuid.Parse(eventIDStr); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, "Invalid tournament ID")
		}
	} else {
		return fiber.NewError(fiber.StatusBadRequest, "Missing event or tournament ID")
	}

	tableNumberStr := c.Params("tableNumber")
	tableNumber, err := strconv.Atoi(tableNumberStr)
	if err != nil || tableNumber <= 0 {
		return fiber.NewError(fiber.StatusBadRequest, "Invalid table number")
	}

	// Query for an in_progress match on this table within the specific event or tournament
	m, err := h.matchRepo.GetInProgressMatchOnTable(c.Context(), tableNumber, eventIDStr, tournamentIDStr)

	lang := getLang(c)
	tMap := i18n.PrecomputedMaps[lang]

	if err != nil || m == nil {
		// No match is in progress on this table.
		return c.Render("public/table-no-match", fiber.Map{
			"TableNumber": tableNumber,
			"T":           tMap,
			"Lang":        lang,
		})
	}

	// Load player names
	playerAName, playerBName := "Player A", "Player B"
	if len(m.TeamA) > 0 {
		playerAName = m.TeamA[0].FullName()
	}
	if len(m.TeamB) > 0 {
		playerBName = m.TeamB[0].FullName()
	}

	matchIDStr := m.ID

	// Load full match data for score form
	t, _ := h.tournamentRepo.GetMeta(c.Context(), m.EventID)
	bestOf := 5
	pointsToWin, pointsMargin := 11, 2
	if t != nil {
		stageRule := t.GetEffectiveStageRule(m.Stage)
		bestOf = stageRule.BestOf
		pointsToWin = stageRule.PointsToWin
		pointsMargin = stageRule.PointsMargin
	}

	type setVM struct {
		Number int
		ScoreA interface{}
		ScoreB interface{}
	}
	var sets []setVM
	existingScores := make(map[int]bun.MatchSetModel)
	if s, err := h.matchRepo.GetSets(c.Context(), matchIDStr); err == nil {
		for _, sm := range s {
			existingScores[sm.SetNumber] = sm
		}
	}
	for i := 1; i <= bestOf; i++ {
		valA, valB := interface{}(""), interface{}("")
		if sm, ok := existingScores[i]; ok {
			valA = sm.ScoreA
			valB = sm.ScoreB
		}
		sets = append(sets, setVM{Number: i, ScoreA: valA, ScoreB: valB})
	}

	eventID := ""
	if t != nil {
		eventID = t.ID
	}

	return c.Render("public/match-score-page", fiber.Map{
		"MatchID":      matchIDStr,
		"EventID":      eventID,
		"Stage":        m.Stage,
		"BestOf":       bestOf,
		"PointsToWin":  pointsToWin,
		"PointsMargin": pointsMargin,
		"PlayerA":      playerAName,
		"PlayerB":      playerBName,
		"Sets":         sets,
		"P1Id":         playerIDOrEmpty(m.TeamA),
		"P2Id":         playerIDOrEmpty(m.TeamB),
		"IsDoubles":    m.MatchType == "doubles",
		"TableNumber":  m.TableNumber,
		"T":            tMap,
		"Lang":         lang,
	})
}

func playerIDOrEmpty(team []*player.Player) string {
	if len(team) == 0 {
		return ""
	}
	return team[0].ID
}
