package handler

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	divisionDomain "table-tennis-backend/internal/domain/division"
	playerDomain "table-tennis-backend/internal/domain/player"
	containerDomain "table-tennis-backend/internal/domain/tournament"

	appTournament "table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/match"
	"table-tennis-backend/internal/application/notification"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/interfaces/http/i18n"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// eventReader is the event repository plus the listing the public score pages use.
type eventReader interface {
	event.Repository
	GetByTournamentID(ctx context.Context, tournamentID uuid.UUID, deep bool) ([]*event.Event, error)
}

type MatchHandler struct {
	playerRepo          playerDomain.Repository
	matchRepo           event.MatchRepository
	tournamentRepo      eventReader
	containerRepo       containerDomain.Repository
	createUC            *match.CreateMatchUseCase
	finishUC            *match.FinishMatchUseCase
	updateScoreUC       *match.UpdateMatchScoreUseCase
	finishTournamentUC  *appTournament.FinishTournamentUseCase
	broadcastPushUC     *notification.BroadcastPushNotificationUseCase
	teamMatchUC         *match.TeamMatchOrchestratorUseCase
	startMatchUC        *match.StartMatchUseCase
	scoreFormViewUC     *match.GetScoreFormViewUseCase
	teamMatchFormViewUC *match.GetTeamMatchFormViewUseCase
	divisionRepo        divisionDomain.Repository
	// confirmScoreUC is optional (wired via WithConfirmMatchScoreUseCase):
	// nil in older callers/tests just leaves the admin proposal-confirm
	// banner/action unavailable, the rest of the handler is unaffected.
	confirmScoreUC *match.ConfirmMatchScoreUseCase
}

func NewMatchHandler(
	createUC *match.CreateMatchUseCase,
	finishUC *match.FinishMatchUseCase,
	updateScoreUC *match.UpdateMatchScoreUseCase,
	playerRepo playerDomain.Repository,
	matchRepo event.MatchRepository,
	tournamentRepo eventReader,
	containerRepo containerDomain.Repository,
	finishTournamentUC *appTournament.FinishTournamentUseCase,
	broadcastPushUC *notification.BroadcastPushNotificationUseCase,
	teamMatchUC *match.TeamMatchOrchestratorUseCase,
	startMatchUC *match.StartMatchUseCase,
	divisionRepo divisionDomain.Repository,
) *MatchHandler {
	return &MatchHandler{
		createUC:            createUC,
		finishUC:            finishUC,
		updateScoreUC:       updateScoreUC,
		playerRepo:          playerRepo,
		matchRepo:           matchRepo,
		tournamentRepo:      tournamentRepo,
		containerRepo:       containerRepo,
		finishTournamentUC:  finishTournamentUC,
		broadcastPushUC:     broadcastPushUC,
		teamMatchUC:         teamMatchUC,
		startMatchUC:        startMatchUC,
		scoreFormViewUC:     match.NewGetScoreFormViewUseCase(matchRepo, tournamentRepo, playerRepo, createUC, teamMatchUC),
		teamMatchFormViewUC: match.NewGetTeamMatchFormViewUseCase(matchRepo, tournamentRepo, playerRepo),
		divisionRepo:        divisionRepo,
	}
}

// WithConfirmMatchScoreUseCase wires the confirm-score use case into an
// already-constructed MatchHandler, enabling AdminConfirmProposal. Kept as a
// setter rather than a NewMatchHandler parameter so every existing call site
// keeps compiling unchanged.
func (h *MatchHandler) WithConfirmMatchScoreUseCase(uc *match.ConfirmMatchScoreUseCase) *MatchHandler {
	h.confirmScoreUC = uc
	return h
}

// divisionName resolves a division ID to its display name, best-effort.
func (h *MatchHandler) divisionName(ctx context.Context, divisionID string) string {
	if divisionID == "" || h.divisionRepo == nil {
		return ""
	}
	d, err := h.divisionRepo.GetById(ctx, divisionID)
	if err != nil || d == nil {
		return ""
	}
	return d.Name
}

func (h *MatchHandler) getOccupiedTables(ctx context.Context, t *event.Event) []int {
	return match.OccupiedTables(ctx, h.matchRepo, t)
}

func (h *MatchHandler) broadcastToTournamentOrEvent(c *fiber.Ctx, eventID string, eventData map[string]string) {
	ctx := c.Context()
	t, err := h.tournamentRepo.GetByID(ctx, eventID)

	var htmlStr string
	if err == nil {
		if matchID, ok := eventData["matchId"]; ok {
			var matched *event.Match
			for i := range t.Matches {
				if t.Matches[i].ID == matchID {
					matched = &t.Matches[i]
					break
				}
			}
			if matched != nil {
				var buf bytes.Buffer
				lang := getLang(c)
				bindData := fiber.Map{"Match": matched, "T": i18n.PrecomputedMaps[lang]}
				if err := c.App().Config().Views.Render(&buf, "admin/partials/match-row", bindData, ""); err == nil {
					searchStr := fmt.Sprintf(`id="match-row-%s"`, matched.ID)
					replaceStr := fmt.Sprintf(`id="match-row-%s" hx-swap-oob="true"`, matched.ID)
					htmlStr = strings.Replace(buf.String(), searchStr, replaceStr, 1)
				}
			}
		}
	}

	broadcastFunc := func(tID string) {
		GlobalBracketHub.Broadcast(tID, eventData)
		if htmlStr != "" {
			GlobalBracketHub.BroadcastHTML(tID, htmlStr)
		}
	}

	if err == nil && t.TournamentID != nil {
		tournamentUUID, _ := uuid.Parse(*t.TournamentID)
		// Broadcast to the tournament dashboard
		broadcastFunc(fmt.Sprintf("tournament_%s", *t.TournamentID))
		if tourneys, err := h.tournamentRepo.GetByTournamentID(ctx, tournamentUUID, false); err == nil {
			for _, tourney := range tourneys {
				broadcastFunc(tourney.ID)
			}
			return
		}
	}
	broadcastFunc(eventID)
}

func (h *MatchHandler) renderScoreFormInternal(c *fiber.Ctx, templateName string) error {
	matchID := c.Params("id")
	if matchID == "" {
		matchID = c.Query("matchId")
		if matchID == "" {
			matchID = c.FormValue("matchId")
		}
	}
	tID := c.Query("tournamentId")
	if tID == "" {
		tID = c.FormValue("tournamentId")
	}
	stage := c.Query("stage")
	if stage == "" {
		stage = c.FormValue("stage")
	}
	bestOf := c.QueryInt("bestOf", 0)
	if bestOf == 0 {
		if val := c.FormValue("bestOf"); val != "" {
			if parsed, err := strconv.Atoi(val); err == nil {
				bestOf = parsed
			}
		}
	}
	if bestOf == 0 {
		bestOf = 5
	}
	p1Id := c.Query("p1Id")
	if p1Id == "" {
		p1Id = c.FormValue("p1Id")
	}
	p2Id := c.Query("p2Id")
	if p2Id == "" {
		p2Id = c.FormValue("p2Id")
	}

	lang := getLang(c)
	tMap := i18n.PrecomputedMaps[lang]

	view, err := h.scoreFormViewUC.Execute(c.Context(), matchID, tID, stage, bestOf, p1Id, p2Id)
	if err != nil {
		return ErrorHandler(err)
	}

	// Team-match flow — delegate to existing team form renderer
	if view.IsTeams {
		tmplName := "admin/partials/team-match-score-form"
		if strings.HasPrefix(templateName, "public/") {
			tmplName = "public/team-match-score-form"
		}
		return h.renderTeamMatchFormInternal(c, view.MatchID, tID, stage, tmplName)
	}

	var tourney *event.Event
	if tID != "" {
		tourney, _ = h.tournamentRepo.GetByIDLite(c.Context(), tID)
	}

	// Player-submitted score awaiting confirmation, if any — see
	// ConfirmMatchScoreUseCase / AdminConfirmProposal below. Admin/QR direct
	// entry (below) remains available and unchanged regardless.
	var proposedSets []event.MatchSet
	var proposedByPlayerID *string
	if m, err := h.matchRepo.GetByID(c.Context(), view.MatchID); err == nil && m != nil {
		proposedSets = m.ProposedSets
		proposedByPlayerID = m.ProposedByPlayerID
	}

	return c.Render(templateName, fiber.Map{
		"MatchID":            view.MatchID,
		"EventID":            view.EventID,
		"Stage":              view.Stage,
		"BestOf":             view.BestOf,
		"PlayerA":            view.PlayerA,
		"PlayerB":            view.PlayerB,
		"Sets":               view.Sets,
		"P1Id":               view.P1Id,
		"P2Id":               view.P2Id,
		"IsSubMatch":         view.IsSubMatch,
		"IsDoubles":          view.IsDoubles,
		"PlayerANames":       view.PlayerANames,
		"PlayerBNames":       view.PlayerBNames,
		"Pin":                view.Pin,
		"RefereeID":          view.RefereeID,
		"TableNumber":        view.TableNumber,
		"TableNumberVal":     view.TableNumberVal,
		"Status":             view.Status,
		"Participants":       view.Participants,
		"Tables":             appTournament.BuildTableVMs(tourney, view.MatchID, h.getOccupiedTables(c.Context(), tourney)),
		"ProposedSets":       proposedSets,
		"ProposedByPlayerID": proposedByPlayerID,
		"T":                  tMap,
	})
}

// resolveOrCreateMatch returns matchID, or -- for a scheduled board card whose
// match row doesn't exist yet ("" / "nil") -- finds/creates it from the
// p1Id/p2Id form values (side A = p1Id).
func (h *MatchHandler) resolveOrCreateMatch(c *fiber.Ctx, matchID, eventID, stage string) (string, error) {
	if matchID != "" && matchID != "nil" {
		return matchID, nil
	}
	p1, p2 := c.FormValue("p1Id"), c.FormValue("p2Id")
	if eventID == "" || p1 == "" || p2 == "" {
		return "", fiber.NewError(fiber.StatusBadRequest, "matchId or p1Id/p2Id required")
	}
	matchType := "singles"
	if t, err := h.tournamentRepo.GetMeta(c.Context(), eventID); err == nil {
		matchType = t.MatchType()
	}
	return h.matchRepo.FindOrCreateMatch(c.Context(), eventID, p1, p2, stage, matchType)
}

// publishScoreUpdate tells viewers about a saved score and, when it has just
// finished the match, announces the result.
func (h *MatchHandler) publishScoreUpdate(c *fiber.Ctx, eventID, matchID string, wasFinished bool, updatedMatch *event.Match) {
	// Broadcast real-time update to all bracket viewers for this event
	var nameA, nameB string
	if t, err := h.tournamentRepo.GetByID(c.Context(), eventID); err == nil {
		for i := range t.Matches {
			if t.Matches[i].ID == matchID {
				matched := &t.Matches[i]
				if len(matched.TeamA) > 0 {
					p := matched.TeamA[0]
					if len(matched.TeamA) > 1 {
						nameA = p.FirstName + " / " + matched.TeamA[1].FirstName
					} else {
						nameA = p.FirstName + " " + p.LastName
					}
				} else {
					nameA = "TBD"
				}
				if len(matched.TeamB) > 0 {
					p := matched.TeamB[0]
					if len(matched.TeamB) > 1 {
						nameB = p.FirstName + " / " + matched.TeamB[1].FirstName
					} else {
						nameB = p.FirstName + " " + p.LastName
					}
				} else {
					nameB = "TBD"
				}
				break
			}
		}
	}
	matchName := nameA + " vs " + nameB

	broadcastData := map[string]string{
		"tournament":   "score_updated",
		"tournamentId": eventID,
		"matchId":      matchID,
	}
	if updatedMatch != nil && updatedMatch.Status == "finished" {
		broadcastData["matchStatus"] = "finished"
		winStr := resultText(c, updatedMatch.WinnerTeam, nameA, nameB, matchName)
		if !wasFinished {
			broadcastData["message"] = fmt.Sprintf(msg(c, "msg.finished_result"), winStr)
		}
	}

	h.broadcastToTournamentOrEvent(c, eventID, broadcastData)

	if !wasFinished && updatedMatch != nil && updatedMatch.Status == "finished" {
		if t, err := h.tournamentRepo.GetByID(c.Context(), eventID); err == nil {
			if updatedMatch.Stage == "group" {
				allDone := true
				hasGroup := false
				for _, tm := range t.Matches {
					if tm.Stage == "group" && tm.TeamMatchID == nil {
						hasGroup = true
						if tm.Status != "finished" {
							allDone = false
							break
						}
					}
				}
				if hasGroup && allDone {
					h.broadcastToTournamentOrEvent(c, eventID, map[string]string{
						"event": "group_stage_finished",
					})
				}
			}
		}
	}

	if !wasFinished && updatedMatch != nil && updatedMatch.Status == "finished" && h.broadcastPushUC != nil {
		winStr := broadcastData["message"]    // "Match finished: nameA defeated nameB"
		title := msg(c, "msg.match_finished") // read before the goroutine: c is reused
		go func() {
			_ = h.broadcastPushUC.Execute(notification.PushMessage{
				Title: title,
				Body:  winStr,
				URL:   "/events/" + eventID + "/tv",
			})
		}()
	}
}

// renderTeamMatchForm re-renders the team match score form into the modal without a page reload.
func (h *MatchHandler) renderTeamMatchForm(c *fiber.Ctx, matchID, eventID, stage string) error {
	return h.renderTeamMatchFormInternal(c, matchID, eventID, stage, "admin/partials/team-match-score-form")
}

func (h *MatchHandler) renderTeamMatchFormInternal(c *fiber.Ctx, matchID, eventID, stage string, templateName string) error {
	view, err := h.teamMatchFormViewUC.Execute(c.Context(), matchID, eventID, stage)
	if err != nil {
		return ErrorHandler(err)
	}

	lang := getLang(c)
	return c.Render(templateName, fiber.Map{
		"T":            i18n.PrecomputedMaps[lang],
		"Lang":         lang,
		"MatchID":      view.MatchID,
		"EventID":      view.EventID,
		"Stage":        view.Stage,
		"BestOf":       view.BestOf,
		"TeamA":        view.TeamA,
		"TeamB":        view.TeamB,
		"TeamFormat":   view.TeamFormat,
		"SubMatches":   view.SubMatches,
		"SquadAP1":     view.SquadAP1,
		"SquadAP2":     view.SquadAP2,
		"SquadAP3":     view.SquadAP3,
		"SquadAP4":     view.SquadAP4,
		"SquadBP4":     view.SquadBP4,
		"SquadBP1":     view.SquadBP1,
		"SquadBP2":     view.SquadBP2,
		"SquadBP3":     view.SquadBP3,
		"Participants": view.Participants,
		"Pin":          view.Pin,
		"RefereeID":    view.RefereeID,
		"TableNumber":  view.TableNumber,
		"Status":       view.Status,
		"Swapped":      view.Swapped,
	})
}

// squadFromForm reads one team's squad selects (side "a" or "b"). Every format
// needs players 1 and 2; olympic/swaythling also need 3. Corbillon instead takes
// an optional doubles pair in slots 3 and 4. ok is false when a required one is missing.
func squadFromForm(c *fiber.Ctx, side, teamFormat string) (squad []string, ok bool) {
	get := func(n int) string { return c.FormValue(fmt.Sprintf("squad_%s_p%d", side, n)) }
	squad = []string{get(1), get(2)}
	if teamFormat == "corbillon" {
		squad = append(squad, get(3), get(4))
	} else {
		squad = append(squad, get(3))
	}
	for i, p := range squad {
		required := i < 2 || teamFormat != "corbillon"
		if required && (p == "" || p == uuid.Nil.String()) {
			return squad, false
		}
	}
	return squad, true
}
