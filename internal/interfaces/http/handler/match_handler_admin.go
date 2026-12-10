package handler

import (
	"errors"
	"fmt"
	"strconv"
	matchApp "table-tennis-backend/internal/application/match"
	"table-tennis-backend/internal/interfaces/http/web"

	"table-tennis-backend/internal/application/notification"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/interfaces/http/i18n"

	"github.com/google/uuid"
)

// AdminConfirmProposal lets an admin verify a player-submitted score
// proposal directly from the admin score form, reusing the exact same
// ConfirmMatchScoreUseCase confirm path an opposing player would use — just
// with isAdmin: true, skipping the opposing-participant check. The admin's
// existing direct score-entry flow (UpdateScore below) remains available and
// unchanged for admins who'd rather just enter the score themselves.
func (h *MatchHandler) AdminConfirmProposal(c *web.Ctx) error {
	matchID := c.Params("id")
	if h.confirmScoreUC == nil {
		return c.Status(web.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.not_available"))
	}
	if err := h.confirmScoreUC.Execute(c.Context(), matchID, nil, true); err != nil {
		return c.Status(web.StatusBadRequest).Render("admin/partials/error-alert", err.Error())
	}
	return h.renderScoreFormInternal(c, "admin/partials/match-score-form")
}

func (h *MatchHandler) Create(c *web.Ctx) error {
	var body struct {
		EventID        string   `json:"tournamentId" form:"tournamentId"`
		MatchType      string   `json:"matchType" form:"matchType"`
		TeamAPlayerIDs []string `json:"teamAPlayerIds" form:"teamAPlayerIds"`
		TeamBPlayerIDs []string `json:"teamBPlayerIds" form:"teamBPlayerIds"`
	}

	if err := c.BodyParser(&body); err != nil {
		return ErrorHandler(err)
	}

	if _, err := uuid.Parse(body.EventID); err != nil {
		return web.NewError(web.StatusBadRequest, "invalid event id")
	}

	var teamA []string
	for _, idStr := range body.TeamAPlayerIDs {
		if _, err := uuid.Parse(idStr); err == nil {
			teamA = append(teamA, idStr)
		}
	}

	var teamB []string
	for _, idStr := range body.TeamBPlayerIDs {
		if _, err := uuid.Parse(idStr); err == nil {
			teamB = append(teamB, idStr)
		}
	}

	newMatch, err := h.createUC.Execute(c.Context(), body.EventID, body.MatchType, teamA, teamB)
	if err != nil {
		return ErrorHandler(err)
	}

	// Score modal requests come without HX-Request header — return JSON with match ID
	if c.Get("HX-Request") == "" {
		return c.JSON(web.Map{"id": newMatch.ID})
	}
	// HTMX requests get the rendered row
	lang := getLang(c)
	return c.Render("admin/partials/match-row", web.Map{"Match": newMatch, "T": i18n.PrecomputedMaps[lang]})
}

func (h *MatchHandler) Finish(c *web.Ctx) error {
	var body struct {
		MatchID    string `json:"matchId" form:"matchId"`
		WinnerTeam string `json:"winnerTeam" form:"winnerTeam"`
	}
	if err := c.BodyParser(&body); err != nil {
		return ErrorHandler(err)
	}

	mUUID, err := uuid.Parse(body.MatchID)
	if err != nil {
		return web.NewError(web.StatusBadRequest, "invalid match ID")
	}

	mModel, err := h.matchRepo.GetState(c.Context(), mUUID.String())
	if err != nil {
		return web.NewError(web.StatusNotFound, "match not found")
	}

	t, err := h.eventRepo.GetByID(c.Context(), mModel.EventID)
	if err != nil {
		return ErrorHandler(err)
	}

	var matched *event.Match
	for i := range t.Matches {
		if t.Matches[i].ID == body.MatchID {
			matched = &t.Matches[i]
			break
		}
	}
	if matched == nil {
		return web.NewError(web.StatusNotFound, "match not found in event list")
	}

	// Delegate bracket advancement + team-match aggregation to the repository transaction
	if err := h.updateScoreUC.DeclareWinner(c.Context(), matched, body.WinnerTeam); err != nil {
		return ErrorHandler(err)
	}

	var nameA, nameB string
	nameA = noticeName(matched.TeamA)
	nameB = noticeName(matched.TeamB)
	winStr := nameA + " vs " + nameB
	if body.WinnerTeam == "A" {
		winStr = fmt.Sprintf(msg(c, "msg.defeated"), nameA, nameB)
	} else if body.WinnerTeam == "B" {
		winStr = fmt.Sprintf(msg(c, "msg.defeated"), nameB, nameA)
	}

	h.broadcastToTournamentOrEvent(c, mModel.EventID, map[string]string{
		"tournament":   "score_updated",
		"tournamentId": mModel.EventID,
		"matchId":      body.MatchID,
		"matchStatus":  string(event.StatusFinished),
		"message":      fmt.Sprintf(msg(c, "msg.finished_result"), winStr),
	})

	// Re-fetch event to render updated row
	t, err = h.eventRepo.GetByID(c.Context(), mModel.EventID)
	if err != nil {
		return ErrorHandler(err)
	}
	var updatedMatched *event.Match
	for i := range t.Matches {
		if t.Matches[i].ID == body.MatchID {
			updatedMatched = &t.Matches[i]
			break
		}
	}
	if updatedMatched == nil {
		return web.NewError(web.StatusNotFound, "match not found")
	}

	lang := getLang(c)
	return c.Render("admin/partials/match-row", web.Map{"Match": updatedMatched, "T": i18n.PrecomputedMaps[lang]})
}

func (h *MatchHandler) ShowScoreForm(c *web.Ctx) error {
	return h.renderScoreFormInternal(c, "admin/partials/match-score-form")
}

// UpdateScore accepts set scores via JSON/form and persists them, auto-resolving winner.
func (h *MatchHandler) UpdateScore(c *web.Ctx) error {
	if c.FormValue("action") == "update_squads" {
		matchID := c.Params("id")
		if matchID == "" {
			matchID = c.FormValue("matchId")
		}
		res, err := h.updateSquadsUC.Execute(c.Context(), matchApp.UpdateSquadsCommand{
			MatchID: matchID,
			SquadA:  squadFromForm(c, "a"),
			SquadB:  squadFromForm(c, "b"),
		})
		var step *matchApp.StepError
		switch {
		case errors.Is(err, matchApp.ErrSquadIncomplete):
			return web.NewError(web.StatusBadRequest, "All required players must be selected for each team")
		case errors.As(err, &step) && step.Step == matchApp.StepMatch:
			return web.NewError(web.StatusNotFound, "parent match not found: "+err.Error())
		case errors.As(err, &step) && step.Step == matchApp.StepEvent:
			return web.NewError(web.StatusInternalServerError, "event not found: "+err.Error())
		case err != nil:
			return web.NewError(web.StatusInternalServerError, err.Error())
		}

		// Line-up changed who plays whom: refresh boards
		h.broadcastToTournamentOrEvent(c, c.FormValue("tournamentId"), map[string]string{
			"tournament":   "score_updated",
			"tournamentId": c.FormValue("tournamentId"),
			"matchId":      matchID,
		})

		// Re-render the team matchup form in-place
		return h.renderTeamMatchForm(c, matchID, c.FormValue("tournamentId"), res.Stage)
	}

	if side := c.FormValue("walkover"); side != "" {
		matchID := c.Params("id")
		if matchID == "" {
			matchID = c.FormValue("matchId")
		}
		eventID := c.FormValue("tournamentId")
		stage := c.FormValue("stage")
		if stage == "" {
			stage = "group"
		}
		matchID, err := h.resolveOrCreateMatch(c, matchID, eventID, stage)
		if err != nil {
			return ErrorHandler(err)
		}

		if err := h.updateScoreUC.ExecuteWalkover(c.Context(), matchID, eventID, stage, side); err != nil {
			return ErrorHandler(err)
		}

		h.broadcastToTournamentOrEvent(c, eventID, map[string]string{
			"tournament":   "score_updated",
			"tournamentId": eventID,
			"matchId":      matchID,
			"matchStatus":  string(event.StatusFinished),
		})

		if c.Get("HX-Request") != "" {
			c.Set("HX-Refresh", "true")
		}
		return c.SendStatus(web.StatusOK)
	}

	if c.FormValue("doubleForfeit") == "true" {
		matchID := c.Params("id")
		if matchID == "" {
			matchID = c.FormValue("matchId")
		}
		eventID := c.FormValue("tournamentId")
		matchID, err := h.resolveOrCreateMatch(c, matchID, eventID, "group")
		if err != nil {
			return ErrorHandler(err)
		}

		if err := h.updateScoreUC.ExecuteDoubleForfeit(c.Context(), matchID, eventID); err != nil {
			return ErrorHandler(err)
		}

		h.broadcastToTournamentOrEvent(c, eventID, map[string]string{
			"tournament":   "score_updated",
			"tournamentId": eventID,
			"matchId":      matchID,
		})

		if c.Get("HX-Request") != "" {
			c.Set("HX-Refresh", "true")
		}
		return c.SendStatus(web.StatusOK)
	}

	matchID := c.Params("id")
	var body struct {
		EventID string   `json:"tournamentId" form:"tournamentId"`
		MatchID string   `json:"matchId" form:"matchId"`
		Stage   string   `json:"stage" form:"stage"`
		P1Id    string   `json:"p1Id" form:"p1Id"`
		P2Id    string   `json:"p2Id" form:"p2Id"`
		Scores  []string `json:"scores" form:"scores[]"`
	}
	if err := c.BodyParser(&body); err != nil {
		return ErrorHandler(err)
	}
	if body.EventID == "" {
		body.EventID = c.FormValue("tournamentId")
	}

	if matchID == "" {
		matchID = body.MatchID
	}

	// Also accept form multi-values
	if len(body.Scores) == 0 {
		for _, s := range c.Request().PostArgs().PeekMulti("scores[]") {
			body.Scores = append(body.Scores, string(s))
		}
	}
	if len(body.Scores) == 0 {
		body.Scores = scoresFromPairs(c)
	}

	res, err := h.submitScoreUC.SubmitAdmin(c.Context(), matchApp.SubmitScoreCommand{
		MatchID:     matchID,
		EventID:     body.EventID,
		Stage:       body.Stage,
		P1ID:        body.P1Id,
		P2ID:        body.P2Id,
		Scores:      body.Scores,
		RefereeID:   c.FormValue("refereeId"),
		TableNumber: formTable(c),
		Forfeit:     c.FormValue("forfeit") == "true",
	})
	var step *matchApp.StepError
	switch {
	case errors.Is(err, matchApp.ErrTableTaken):
		c.Set("HX-Trigger", toastTrigger(msg(c, "msg.table_occupied"), "error"))
		return web.NewError(web.StatusBadRequest, "Table is occupied")
	case errors.As(err, &step) && step.Step == matchApp.StepCreate:
		return web.NewError(web.StatusInternalServerError, "Failed to create match: "+err.Error())
	case err != nil:
		return ErrorHandler(err)
	}
	matchID, body.Stage = res.MatchID, res.Stage
	prevStatus, scored := res.PrevStatus, res.After

	// Broadcast real-time update to all bracket viewers for this event
	var nameA, nameB string
	if t, err := h.eventRepo.GetByID(c.Context(), body.EventID); err == nil {
		for i := range t.Matches {
			if t.Matches[i].ID == matchID {
				matched := &t.Matches[i]
				nameA = noticeName(matched.TeamA)
				nameB = noticeName(matched.TeamB)
				break
			}
		}
	}
	matchName := nameA + " vs " + nameB

	broadcastData := map[string]string{
		"tournament":   "score_updated",
		"tournamentId": body.EventID,
		"matchId":      matchID,
	}
	if scored != nil && scored.Status == event.StatusFinished {
		broadcastData["matchStatus"] = string(event.StatusFinished)
		if prevStatus != event.StatusFinished {
			broadcastData["message"] = fmt.Sprintf(msg(c, "msg.finished_result"), matchName)
		}
	}

	h.broadcastToTournamentOrEvent(c, body.EventID, broadcastData)

	if scored != nil && scored.Status == event.StatusFinished && prevStatus != event.StatusFinished {
		h.announceGroupStageFinished(c, body.EventID, scored.Stage)
	}

	// If this was a sub-match, return to the team matchup form instead of refreshing
	if scored != nil && scored.TeamMatchID != nil {
		return h.renderTeamMatchForm(c, *scored.TeamMatchID, body.EventID, body.Stage)
	}

	if c.Get("HX-Request") != "" {
		c.Set("HX-Refresh", "true")
	}
	return c.SendStatus(web.StatusOK)
}

// Start sets a match status to in_progress, persists to DB, broadcasts WS update, and renders updated row.
// MoveTable moves a running match to another table and refreshes the boards.
func (h *MatchHandler) MoveTable(c *web.Ctx) error {
	table, err := strconv.Atoi(c.FormValue("tableNumber"))
	if err != nil {
		return web.NewError(web.StatusBadRequest, "tableNumber is required")
	}
	matchID := c.Params("id")
	eventID, err := h.startMatchUC.MoveTable(c.Context(), matchID, table)
	if errors.Is(err, event.ErrTableOccupied) {
		c.Set("HX-Trigger", toastTrigger(fmt.Sprintf(msg(c, "msg.table_n_occupied"), table), "error"))
		return c.SendStatus(web.StatusConflict)
	}
	if err != nil {
		return ErrorHandler(err)
	}
	h.broadcastToTournamentOrEvent(c, eventID, map[string]string{
		"tournament":   "score_updated",
		"tournamentId": eventID,
		"matchId":      matchID,
	})
	return c.SendStatus(web.StatusOK)
}

func (h *MatchHandler) Start(c *web.Ctx) error {
	matchID := c.Params("id")
	if matchID == "" {
		matchID = c.FormValue("matchId")
	}

	tID := c.Query("tournamentId")
	if tID == "" {
		tID = c.FormValue("tournamentId")
	}
	p1Id := c.Query("p1Id")
	if p1Id == "" {
		p1Id = c.FormValue("p1Id")
	}
	p2Id := c.Query("p2Id")
	if p2Id == "" {
		p2Id = c.FormValue("p2Id")
	}
	stage := c.Query("stage")
	if stage == "" {
		stage = c.FormValue("stage")
	}
	if stage == "" {
		stage = "group"
	}

	// Fetch fully loaded event to get table counts & division details
	var t *event.Event
	var err error

	if !matchApp.IsValidMatchID(matchID) {
		// Try to create from tournamentId, p1Id, p2Id, stage
		if tID != "" && p1Id != "" && p2Id != "" {
			matchType := "singles"
			if t, err = h.eventRepo.GetByID(c.Context(), tID); err == nil {
				matchType = t.MatchType()
			}
			newID, err := h.matchRepo.FindOrCreateMatch(c.Context(), tID, p1Id, p2Id, stage, matchType)
			if err != nil {
				return ErrorHandler(err)
			}
			matchID = newID
		}
	} else {
		mUUID, err := uuid.Parse(matchID)
		if err == nil {
			if m, err := h.matchRepo.GetState(c.Context(), mUUID.String()); err == nil {
				tID = m.EventID
				stage = m.Stage
			}
		}
	}

	if !matchApp.IsValidMatchID(matchID) {
		return web.NewError(web.StatusNotFound, "Match not found")
	}

	if t == nil && tID != "" {
		t, err = h.eventRepo.GetByID(c.Context(), tID)
		if err != nil {
			return ErrorHandler(err)
		}
	}

	// Starting a team match also creates its individual sub-matches (M1..M5).
	if t != nil && t.Type == "teams" {
		teamAID, teamBID := p1Id, p2Id
		if teamAID == "" || teamBID == "" {
			for i := range t.Matches {
				if t.Matches[i].ID == matchID && len(t.Matches[i].TeamA) > 0 && len(t.Matches[i].TeamB) > 0 {
					teamAID, teamBID = t.Matches[i].TeamA[0].ID, t.Matches[i].TeamB[0].ID
				}
			}
		}
		var teamA, teamB *event.Team
		for _, tm := range t.Teams {
			if tm.ID == teamAID {
				teamA = tm
			}
			if tm.ID == teamBID {
				teamB = tm
			}
		}
		if teamA != nil && teamB != nil {
			format := t.TeamFormat
			if format == "" {
				format = "olympic"
			}
			if err := h.teamMatchUC.EnsureTeamSubMatches(c.Context(), matchID, teamA, teamB, format, stage); err != nil {
				return ErrorHandler(err)
			}
		}
	}

	tableNumber := formTable(c)

	cmd := event.StartMatchCommand{
		MatchID:     matchID,
		EventID:     tID,
		TableNumber: tableNumber,
	}

	res, err := h.startMatchUC.Execute(c.Context(), cmd)
	if err != nil {
		if err == event.ErrTableOccupied {
			text := msg(c, "msg.all_tables_occupied")
			if tableNumber != nil {
				text = fmt.Sprintf(msg(c, "msg.table_n_occupied"), *tableNumber)
			}
			c.Set("HX-Trigger", toastTrigger(text, "error"))
			var matched *event.Match
			if t != nil {
				for i := range t.Matches {
					if t.Matches[i].ID == matchID {
						matched = &t.Matches[i]
						break
					}
				}
			}
			if matched == nil {
				return web.NewError(web.StatusNotFound, "Match not found in event list")
			}
			lang := getLang(c)
			return c.Render("admin/partials/match-row", web.Map{"Match": matched, "T": i18n.PrecomputedMaps[lang]})
		}
		return ErrorHandler(err)
	}

	tblNum := ""
	if res.TableNumber > 0 {
		tblNum = fmt.Sprintf("%d", res.TableNumber)
	}
	divisionID := ""
	if t != nil {
		for i := range t.Matches {
			if t.Matches[i].ID == matchID {
				divisionID = t.Matches[i].DivisionID
				break
			}
		}
	}
	divisionName := h.divisionName(c.Context(), divisionID)

	// Broadcast WS. "event" makes the TV screen announce the call.
	h.broadcastToTournamentOrEvent(c, tID, map[string]string{
		"tournament":   "score_updated",
		"tournamentId": tID,
		"matchId":      matchID,
		"event":        "start_match",
		"p1":           res.PlayerAName,
		"p2":           res.PlayerBName,
		"tableNumber":  tblNum,
		"stage":        stage,
		"division":     divisionName,
	})

	if h.broadcastPushUC != nil {
		tblStr := ""
		if res.TableNumber > 0 {
			tblStr = fmt.Sprintf(msg(c, "msg.table_prefix"), res.TableNumber)
		}
		title := msg(c, "msg.called_title") // read before the goroutine: c is reused
		sendPushAsync(h.broadcastPushUC, notification.PushMessage{
			Title: title,
			Body:  fmt.Sprintf("%s%s vs %s", tblStr, res.PlayerAName, res.PlayerBName),
			URL:   "/events/" + tID + "/tv",
		})

		// Headers are read as Latin-1, so accented names must be \u escaped.
		c.Append("HX-Trigger", fmt.Sprintf(`{"match-started": {"p1": %s, "p2": %s, "table": %s, "stage": %s, "division": %s}}`,
			strconv.QuoteToASCII(res.PlayerAName), strconv.QuoteToASCII(res.PlayerBName), strconv.QuoteToASCII(tblNum), strconv.QuoteToASCII(stage), strconv.QuoteToASCII(divisionName)))
	}

	t, err = h.eventRepo.GetByID(c.Context(), tID)
	if err != nil {
		return ErrorHandler(err)
	}
	var matched *event.Match
	for i := range t.Matches {
		if t.Matches[i].ID == matchID {
			matched = &t.Matches[i]
			break
		}
	}
	if matched == nil {
		return web.NewError(web.StatusNotFound, "Match not found in event list")
	}
	lang := getLang(c)
	return c.Render("admin/partials/match-row", web.Map{"Match": matched, "T": i18n.PrecomputedMaps[lang]})
}

// Reset reverts a match back to "scheduled", clearing all sets, winner, and table assignment.
func (h *MatchHandler) Reset(c *web.Ctx) error {
	mUUID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return web.NewError(web.StatusBadRequest, "invalid match ID")
	}

	m, err := h.matchRepo.GetState(c.Context(), mUUID.String())
	if err != nil {
		return web.NewError(web.StatusNotFound, "match not found")
	}

	if err := h.matchRepo.ResetMatch(c.Context(), c.Params("id")); err != nil {
		return ErrorHandler(err)
	}

	h.updateScoreUC.GroupResultChanged(c.Context(), m.EventID, m.Stage)

	h.broadcastToTournamentOrEvent(c, m.EventID, map[string]string{
		"tournament":   "score_updated",
		"tournamentId": m.EventID,
		"matchId":      m.ID,
	})

	c.Set("HX-Trigger", "reload-bracket, reload-matches")
	return c.SendStatus(web.StatusOK)
}
