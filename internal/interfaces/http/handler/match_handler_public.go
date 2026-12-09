package handler

import (
	"fmt"
	"strconv"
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
		matchID := c.Params("id")
		if matchID == "" {
			matchID = c.FormValue("matchId")
		}
		if matchID == "" || matchID == "nil" || matchID == "null" || matchID == "undefined" {
			return c.SendString("<div class='text-red-400 font-mono text-sm'>" + msg(c, "msg.match_not_found") + "</div>")
		}
		parentUUID, _ := uuid.Parse(matchID)
		parent, err := h.matchRepo.GetState(c.Context(), parentUUID.String())
		if err != nil {
			return inlineError(c, msg(c, "msg.match_not_found")+": ", err)
		}
		if closedToPublic(c, parent.Status) {
			return matchClosed(c)
		}
		// Which event this is comes from the stored match, never from the form.
		eventID := parent.EventID

		// Validate PIN against event participants and officials if provided (optional)
		submittedPin := c.FormValue("pin")
		var updaterPlayerID string
		if submittedPin != "" {
			updaterPlayerID, _ = h.tournamentRepo.GetParticipantOrOfficialByPIN(c.Context(), parent.EventID, submittedPin)
		}

		t, err := h.tournamentRepo.GetMeta(c.Context(), parent.EventID)
		if err != nil {
			return inlineError(c, msg(c, "msg.event_not_found")+": ", err)
		}

		teamFormat := t.TeamFormat
		if teamFormat == "" {
			teamFormat = "olympic"
		}

		squadA, okA := squadFromForm(c, "a", teamFormat)
		squadB, okB := squadFromForm(c, "b", teamFormat)
		if !okA || !okB {
			return c.SendString("<div class='text-red-400 font-mono text-sm'>" + msg(c, "msg.team_players_required") + "</div>")
		}

		err = h.teamMatchUC.UpdateTeamSquads(c.Context(), matchID, squadA, squadB, teamFormat, parent.Stage)
		if err != nil {
			return inlineError(c, msg(c, "msg.submatch_failed")+": ", err)
		}

		// Line-up changed who plays whom: refresh boards
		h.broadcastToTournamentOrEvent(c, eventID, map[string]string{
			"tournament":   "score_updated",
			"tournamentId": eventID,
			"matchId":      matchID,
		})

		// Update table number if provided in squad update form
		tableNumberStr := c.FormValue("tableNumber")
		if tableNumberStr != "" {
			if tNum, err := strconv.Atoi(tableNumberStr); err == nil {
				parent.TableNumber = &tNum
			}
		} else {
			parent.TableNumber = nil
		}
		refereeStr := (*string)(nil)
		if refereeIDStr != "" {
			refereeStr = &refereeIDStr
		} else if updaterPlayerID != "" {
			refereeStr = &updaterPlayerID
		} else if parent.RefereeID != nil {
			s := *parent.RefereeID
			refereeStr = &s
		}
		_ = h.matchRepo.UpdateMetadata(c.Context(), parent.ID, refereeStr, parent.TableNumber)

		// Re-render the team matchup form in-place for public
		return h.renderTeamMatchFormInternal(c, matchID, eventID, parent.Stage, "public/team-match-score-form")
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
		return c.SendString("<div class='text-red-400 font-mono text-sm'>Bad Request</div>")
	}

	if matchID == "" {
		matchID = body.MatchID
	}

	// If still no matchID, look for existing match first, then create on the fly
	if (matchID == "" || matchID == "nil" || matchID == "null" || matchID == "undefined") && body.P1Id != "" && body.P2Id != "" {
		if existing, err := h.matchRepo.GetMatchByParticipants(c.Context(), body.EventID, body.P1Id, body.P2Id, body.Stage); err == nil && existing != nil {
			matchID = existing.ID
		}

		if matchID == "" || matchID == "nil" || matchID == "null" || matchID == "undefined" {
			matchType := "singles"
			if t, err := h.tournamentRepo.GetMeta(c.Context(), body.EventID); err == nil {
				matchType = t.MatchType()
			}

			m, err := h.createUC.Execute(c.Context(), body.EventID, matchType, []string{body.P1Id}, []string{body.P2Id}, body.Stage)
			if err == nil {
				matchID = m.ID
			} else {
				return inlineError(c, msg(c, "msg.create_match_failed")+": ", err)
			}
		}
	}

	if matchID == "" || matchID == "nil" || matchID == "null" || matchID == "undefined" {
		return c.SendString("<div class='text-red-400 font-mono text-sm'>" + msg(c, "msg.match_not_found") + "</div>")
	}

	// Fetch match from DB
	mUUID, err := uuid.Parse(matchID)
	if err != nil {
		return c.SendString("<div class='text-red-400 font-mono text-sm'>" + msg(c, "msg.invalid_match_id") + "</div>")
	}
	m, err := h.matchRepo.GetState(c.Context(), mUUID.String())
	if err != nil {
		return c.SendString("<div class='text-red-400 font-mono text-sm'>" + msg(c, "msg.match_not_found") + "</div>")
	}
	if closedToPublic(c, m.Status) {
		return matchClosed(c)
	}
	// Event and stage decide the scoring rules and Elo, so they come from the
	// stored match, never from the form.
	body.EventID, body.Stage = m.EventID, m.Stage

	// Update table number if provided. The public singles score form has no
	// tableNumber field at all (unlike the admin form / team squad form), so
	// an empty value here just means "not submitted" — leave m.TableNumber
	// as loaded from the DB rather than clearing an existing assignment,
	// otherwise every public score update (e.g. via the table-QR flow) would
	// silently un-assign the match from its table.
	storedTable := m.TableNumber
	tableNumberStr := c.FormValue("tableNumber")
	if tableNumberStr != "" {
		if tNum, err := strconv.Atoi(tableNumberStr); err == nil {
			if h.updateScoreUC.TableTaken(c.Context(), m.EventID, matchID, tNum) {
				return c.SendString("<div class='text-red-400 font-mono text-sm'>" + msg(c, "msg.table_occupied") + "</div>")
			}
			m.TableNumber = &tNum
		}
	}

	// Update and persist referee (leaving it unchanged if not provided) and table number
	refereeStr := (*string)(nil)
	if refereeIDStr != "" {
		refereeStr = &refereeIDStr
	} else if m.RefereeID != nil {
		s := *m.RefereeID
		refereeStr = &s
	}
	metadataChanged := !samePtr(refereeStr, m.RefereeID) || !samePtr(m.TableNumber, storedTable)
	if metadataChanged {
		_ = h.matchRepo.UpdateMetadata(c.Context(), matchID, refereeStr, m.TableNumber)
	}

	// Support split A/B scores from form
	if len(body.Scores) == 0 {
		as := c.Request().PostArgs().PeekMulti("scores[]_a")
		bs := c.Request().PostArgs().PeekMulti("scores[]_b")
		for i := 0; i < len(as) && i < len(bs); i++ {
			aStr := string(as[i])
			bStr := string(bs[i])
			if aStr != "" && bStr != "" {
				body.Scores = append(body.Scores, aStr+"-"+bStr)
			}
		}
	}

	isForfeit := c.FormValue("forfeit") == "true"
	// A retried or double-tapped submit of what is already stored changes
	// nothing: skip the save (and its Elo and group work) and the broadcast.
	unchanged := !metadataChanged && !isForfeit && m.Status == event.StatusInProgress && h.storedSetsMatch(c, matchID, body.Scores)
	if !unchanged {
		if err := h.updateScoreUC.Execute(c.Context(), matchID, body.Scores, body.EventID, body.Stage, isForfeit); err != nil {
			return inlineError(c, "", err)
		}
	}

	// Fetch updated status to check if finished
	updatedMatch, err := m, error(nil)
	if !unchanged {
		updatedMatch, err = h.matchRepo.GetState(c.Context(), m.ID)
	}
	if err == nil && m.Status != event.StatusFinished && updatedMatch.Status == event.StatusFinished {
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
	return c.SendString("<div class='text-red-400 font-mono text-sm'>" + i18n.PrecomputedMaps[getLang(c)]["score_pub.match_closed"] + "</div>")
}

// storedSetsMatch reports whether raw, the submitted set scores, is exactly
// what the match already stores.
func (h *MatchHandler) storedSetsMatch(c *web.Ctx, matchID string, raw []string) bool {
	want, err := matchApp.ParseSetScores(raw)
	if err != nil || len(want) == 0 {
		return false
	}
	have, err := h.matchRepo.GetSets(c.Context(), matchID)
	if err != nil || len(have) != len(want) {
		return false
	}
	for i := range want {
		if have[i].Number != want[i].Number || have[i].ScoreA != want[i].ScoreA || have[i].ScoreB != want[i].ScoreB {
			return false
		}
	}
	return true
}

// samePtr reports whether two optional values are both unset or equal.
func samePtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
