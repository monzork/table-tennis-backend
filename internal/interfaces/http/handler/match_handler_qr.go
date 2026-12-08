package handler

import (
	"strconv"
	"sync"
	tournamentDomain "table-tennis-backend/internal/domain/event"

	"table-tennis-backend/internal/domain/player"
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
	m, err := h.matchRepo.GetState(c.Context(), mUUID.String())
	if err != nil {
		return fiber.NewError(fiber.StatusNotFound, "Match not found")
	}

	// Names, event rules and sets are independent: fetch them together, and
	// both players in one query.
	idA, idB := playerIDOrEmpty(m.TeamA), playerIDOrEmpty(m.TeamB)
	var players []*player.Player
	var t *tournamentDomain.Event
	var savedSets []tournamentDomain.MatchSet
	var wg sync.WaitGroup
	wg.Go(func() { players, _ = h.playerRepo.GetByIDs(c.Context(), []string{idA, idB}) })
	wg.Go(func() { t, _ = h.tournamentRepo.GetMeta(c.Context(), m.EventID) })
	wg.Go(func() { savedSets, _ = h.matchRepo.GetSets(c.Context(), matchIDStr) })
	wg.Wait()

	playerAName, playerBName := "Player A", "Player B"
	for _, p := range players {
		switch p.ID {
		case idA:
			playerAName = p.FullName()
		case idB:
			playerBName = p.FullName()
		}
	}

	lang := getLang(c)
	tMap := i18n.PrecomputedMaps[lang]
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
	existingScores := make(map[int]tournamentDomain.MatchSet)
	for _, sm := range savedSets {
		existingScores[sm.Number] = sm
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
		"P1Id":        playerIDOrEmpty(m.TeamA),
		"P2Id":        playerIDOrEmpty(m.TeamB),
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
	existingScores := make(map[int]tournamentDomain.MatchSet)
	if s, err := h.matchRepo.GetSets(c.Context(), matchIDStr); err == nil {
		for _, sm := range s {
			existingScores[sm.Number] = sm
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
