package handler

import (
	"errors"
	"fmt"
	matchApp "table-tennis-backend/internal/application/match"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/interfaces/http/i18n"
	"table-tennis-backend/internal/interfaces/http/web"

	"github.com/google/uuid"
)

func (h *MatchHandler) ShowPublicScoreForm(c *web.Ctx) error {
	return h.renderScoreFormInternal(c, "public/match-score-form")
}

// UpdatePublicScore accepts set scores from the public form (no login or PIN, so
// players can score by QR code; finished matches are admin-only) and persists them, notifying admin if finished by referee.
func (h *MatchHandler) UpdatePublicScore(c *web.Ctx) error {
	refereeIDStr := c.FormValue("refereeId")
	isRefereeSubmission := refereeIDStr != ""

	if c.FormValue("action") == "update_squads" {
		return h.updatePublicSquads(c)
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
		return errorLine(c, "Bad Request")
	}
	if matchID == "" {
		matchID = body.MatchID
	}
	// A real id is checked here; a missing one may still be created from p1Id/p2Id.
	if matchApp.IsValidMatchID(matchID) {
		if _, err := uuid.Parse(matchID); err != nil {
			return errorLine(c, msg(c, "msg.invalid_match_id"))
		}
	}
	if len(body.Scores) == 0 {
		body.Scores = scoresFromPairs(c)
	}

	isAdmin, _ := c.Locals("IsAdminSession").(bool)
	res, err := h.submitScoreUC.SubmitPublic(c.Context(), matchApp.SubmitScoreCommand{
		MatchID:     matchID,
		EventID:     body.EventID,
		Stage:       body.Stage,
		P1ID:        body.P1Id,
		P2ID:        body.P2Id,
		Scores:      body.Scores,
		RefereeID:   refereeIDStr,
		TableNumber: formTable(c),
		Forfeit:     c.FormValue("forfeit") == "true",
		IsAdmin:     isAdmin,
	})
	var step *matchApp.StepError
	switch {
	case errors.Is(err, matchApp.ErrMatchNotFound):
		return errorLine(c, msg(c, "msg.match_not_found"))
	case errors.Is(err, matchApp.ErrMatchClosed):
		return matchClosed(c)
	case errors.Is(err, matchApp.ErrTableTaken):
		return errorLine(c, msg(c, "msg.table_occupied"))
	case errors.As(err, &step) && step.Step == matchApp.StepCreate:
		return inlineError(c, msg(c, "msg.create_match_failed")+": ", err)
	case err != nil:
		return inlineError(c, "", err)
	}
	m, updatedMatch, unchanged := res.Before, res.After, res.Unchanged
	matchID, body.EventID = res.MatchID, res.EventID
	if unchanged {
		updatedMatch = m
	}

	if updatedMatch != nil && m.Status != event.StatusFinished && updatedMatch.Status == event.StatusFinished {
		// If it's a referee submission, notify admin
		if isRefereeSubmission && m.RefereeID != nil {
			// Referee and both sides in one query.
			idA, idB := playerIDOrEmpty(m.TeamA), playerIDOrEmpty(m.TeamB)
			names := map[string]string{}
			if people, err := h.playerRepo.GetByIDs(c.Context(), []string{*m.RefereeID, idA, idB}); err == nil {
				for _, p := range people {
					names[p.ID] = p.FullName()
				}
			}
			refName := names[*m.RefereeID]
			if refName == "" {
				refName = msg(c, "msg.referee")
			}
			pAName, pBName := names[idA], names[idB]

			tableInfo := ""
			if m.TableNumber != nil {
				tableInfo = fmt.Sprintf(msg(c, "msg.on_table"), *m.TableNumber)
			}

			winStr := resultText(c, updatedMatch.WinnerTeam, pAName, pBName, pAName+" vs "+pBName)

			h.broadcastToTournamentOrEvent(c, body.EventID, map[string]string{
				"tournament": "referee_notification",
				"message":    fmt.Sprintf(msg(c, "msg.referee_finished"), refName, tableInfo, winStr),
			})
		}
	}

	if !unchanged {
		h.publishScoreUpdate(c, body.EventID, matchID, m.Status == event.StatusFinished, false, updatedMatch)
	}

	if c.Get("HX-Request") != "" {
		if updatedMatch != nil && updatedMatch.Status == event.StatusFinished {
			// Immediately replace the URL in the browser to prevent users from refreshing and getting the next match on the same table.
			c.Set("HX-Replace-Url", "/events/"+updatedMatch.EventID)

			if updatedMatch.TeamMatchID != nil {
				return c.SendString(`
				<div id="public-score-form" hx-swap-oob="outerHTML" class="text-center py-8 animate-fade-in">
					<div class="w-20 h-20 bg-green-500/10 rounded-full flex items-center justify-center mx-auto mb-6 shadow-[0_0_30px_rgba(34,197,94,0.2)]">
						<svg class="w-10 h-10 text-green-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7"></path>
						</svg>
					</div>
					<h3 class="text-2xl font-black uppercase tracking-tight text-white mb-2">` + msg(c, "msg.set_finished") + `</h3>
					<p class="text-gray-400 text-sm font-mono mb-8">` + msg(c, "msg.set_recorded") + `</p>
					<button type="button" onclick="document.getElementById('public-score-modal')?.close()" class="bg-white hover:bg-gray-200 text-black font-black py-4 px-10 rounded-2xl transition-all uppercase tracking-widest text-xs shadow-lg">
						` + msg(c, "msg.return_bracket") + `
					</button>
				</div>`)
			}

			// Return a beautiful success component to replace the form out-of-band
			return c.SendString(`
			<div id="public-score-form" hx-swap-oob="outerHTML" class="text-center py-8 animate-fade-in">
				<div class="w-20 h-20 bg-green-500/10 rounded-full flex items-center justify-center mx-auto mb-6 shadow-[0_0_30px_rgba(34,197,94,0.2)]">
					<svg class="w-10 h-10 text-green-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7"></path>
					</svg>
				</div>
				<h3 class="text-2xl font-black uppercase tracking-tight text-white mb-2">` + msg(c, "msg.match_finished") + `</h3>
				<p class="text-gray-400 text-sm font-mono mb-8">` + msg(c, "msg.match_recorded") + `</p>
				<button type="button" onclick="window.close(); window.location.replace('/events/` + updatedMatch.EventID + `')" class="bg-white hover:bg-gray-200 text-black font-black py-4 px-10 rounded-2xl transition-all uppercase tracking-widest text-xs shadow-lg">
					` + msg(c, "msg.close_return") + `
				</button>
				<script>
					setTimeout(() => {
						window.close();
						setTimeout(() => window.location.replace('/events/` + updatedMatch.EventID + `'), 100);
					}, 3000);
				</script>
			</div>`)
		} else {
			// Match still in progress, just show an inline success message in the #public-score-result div
			c.Set("HX-Trigger", toastTrigger(msg(c, "msg.score_saved"), "success"))
			return c.SendString(`<div class='text-green-400 font-mono text-sm'>` + msg(c, "msg.score_saved_continue") + `</div>`)
		}
	}
	return c.SendStatus(web.StatusOK)
}

// closedToPublic reports whether only an admin may still change the match.
func closedToPublic(c *web.Ctx, status event.Status) bool {
	isAdmin, _ := c.Locals("IsAdminSession").(bool)
	return status == event.StatusFinished && !isAdmin
}

func matchClosed(c *web.Ctx) error {
	return errorLine(c, i18n.PrecomputedMaps[getLang(c)]["score_pub.match_closed"])
}

// updatePublicSquads stores a team tie's line-up from the public form.
func (h *MatchHandler) updatePublicSquads(c *web.Ctx) error {
	matchID := c.Params("id")
	if matchID == "" {
		matchID = c.FormValue("matchId")
	}
	isAdmin, _ := c.Locals("IsAdminSession").(bool)
	res, err := h.updateSquadsUC.Execute(c.Context(), matchApp.UpdateSquadsCommand{
		MatchID:     matchID,
		SquadA:      squadFromForm(c, "a"),
		SquadB:      squadFromForm(c, "b"),
		Public:      true,
		IsAdmin:     isAdmin,
		Pin:         c.FormValue("pin"),
		RefereeID:   c.FormValue("refereeId"),
		TableNumber: formTable(c),
	})
	if res != nil {
		// Line-up changed who plays whom: refresh boards
		h.broadcastToTournamentOrEvent(c, res.EventID, map[string]string{
			"tournament":   "score_updated",
			"tournamentId": res.EventID,
			"matchId":      matchID,
		})
	}
	var step *matchApp.StepError
	switch {
	case errors.Is(err, matchApp.ErrMatchNotFound):
		return errorLine(c, msg(c, "msg.match_not_found"))
	case errors.Is(err, matchApp.ErrMatchClosed):
		return matchClosed(c)
	case errors.Is(err, matchApp.ErrSquadIncomplete):
		return errorLine(c, msg(c, "msg.team_players_required"))
	case errors.As(err, &step) && step.Step == matchApp.StepMatch:
		return inlineError(c, msg(c, "msg.match_not_found")+": ", err)
	case errors.As(err, &step) && step.Step == matchApp.StepEvent:
		return inlineError(c, msg(c, "msg.event_not_found")+": ", err)
	case errors.As(err, &step) && step.Step == matchApp.StepSquads:
		return inlineError(c, msg(c, "msg.submatch_failed")+": ", err)
	case err != nil:
		return inlineError(c, "", err)
	}

	// Re-render the team matchup form in-place for public
	return h.renderTeamMatchFormInternal(c, matchID, res.EventID, res.Stage, "public/team-match-score-form")
}
