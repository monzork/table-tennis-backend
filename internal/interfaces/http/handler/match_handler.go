package handler

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	divisionDomain "table-tennis-backend/internal/domain/division"
	playerDomain "table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/interfaces/http/web"

	appevent "table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/match"
	"table-tennis-backend/internal/application/notification"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/interfaces/http/i18n"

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
	eventRepo           eventReader
	createUC            *match.CreateMatchUseCase
	updateScoreUC       *match.UpdateMatchScoreUseCase
	finishTournamentUC  *appevent.FinishEventUseCase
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
	submitScoreUC  *match.SubmitScoreUseCase
	updateSquadsUC *match.UpdateSquadsUseCase
}

func NewMatchHandler(
	createUC *match.CreateMatchUseCase,
	updateScoreUC *match.UpdateMatchScoreUseCase,
	playerRepo playerDomain.Repository,
	matchRepo event.MatchRepository,
	eventRepo eventReader,
	finishTournamentUC *appevent.FinishEventUseCase,
	broadcastPushUC *notification.BroadcastPushNotificationUseCase,
	teamMatchUC *match.TeamMatchOrchestratorUseCase,
	startMatchUC *match.StartMatchUseCase,
	divisionRepo divisionDomain.Repository,
) *MatchHandler {
	return &MatchHandler{
		createUC:            createUC,
		updateScoreUC:       updateScoreUC,
		playerRepo:          playerRepo,
		matchRepo:           matchRepo,
		eventRepo:           eventRepo,
		finishTournamentUC:  finishTournamentUC,
		broadcastPushUC:     broadcastPushUC,
		teamMatchUC:         teamMatchUC,
		startMatchUC:        startMatchUC,
		scoreFormViewUC:     match.NewGetScoreFormViewUseCase(matchRepo, eventRepo, playerRepo, createUC, teamMatchUC),
		teamMatchFormViewUC: match.NewGetTeamMatchFormViewUseCase(matchRepo, eventRepo, playerRepo),
		divisionRepo:        divisionRepo,
		submitScoreUC:       match.NewSubmitScoreUseCase(matchRepo, createUC, updateScoreUC),
		updateSquadsUC:      match.NewUpdateSquadsUseCase(matchRepo, eventRepo, teamMatchUC),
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

func (h *MatchHandler) broadcastToTournamentOrEvent(c *web.Ctx, eventID string, eventData map[string]string) {
	ctx := c.Context()

	// The match alone is enough for the out-of-band row; loading the whole event
	// for every broadcast was the costliest read of a score update.
	var htmlStr string
	if matchID, ok := eventData["matchId"]; ok {
		if matched, err := h.matchRepo.GetByID(ctx, matchID); err == nil {
			var buf bytes.Buffer
			bindData := web.Map{"Match": matched, "T": i18n.PrecomputedMaps[getLang(c)]}
			if err := c.App().Views().Render(&buf, "admin/partials/match-row", bindData, ""); err == nil {
				searchStr := fmt.Sprintf(`id="match-row-%s"`, matched.ID)
				replaceStr := fmt.Sprintf(`id="match-row-%s" hx-swap-oob="true"`, matched.ID)
				htmlStr = strings.Replace(buf.String(), searchStr, replaceStr, 1)
			}
		}
	}
	meta, err := h.eventRepo.GetMeta(ctx, eventID)

	broadcastFunc := func(tID string) {
		GlobalBracketHub.Broadcast(tID, eventData)
		if htmlStr != "" {
			// The row follows the message and keeps its decision about the boards.
			GlobalBracketHub.broadcastRaw(tID, []byte(htmlStr), eventData[keepBoardsKey] != "")
		}
	}

	if err == nil && meta.TournamentID != nil {
		tournamentUUID, _ := uuid.Parse(*meta.TournamentID)
		// Broadcast to the tournament dashboard
		broadcastFunc(fmt.Sprintf("tournament_%s", *meta.TournamentID))
		if tourneys, err := h.eventRepo.GetByTournamentID(ctx, tournamentUUID, false); err == nil {
			for _, tourney := range tourneys {
				broadcastFunc(tourney.ID)
			}
			return
		}
	}
	broadcastFunc(eventID)
}

func (h *MatchHandler) renderScoreFormInternal(c *web.Ctx, templateName string) error {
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
		tourney, _ = h.eventRepo.GetByIDLite(c.Context(), tID)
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

	return c.Render(templateName, web.Map{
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
		"Tables":             appevent.BuildTableVMs(tourney, view.MatchID, h.getOccupiedTables(c.Context(), tourney)),
		"ProposedSets":       proposedSets,
		"ProposedByPlayerID": proposedByPlayerID,
		"T":                  tMap,
	})
}

// resolveOrCreateMatch returns matchID, or -- for a scheduled board card whose
// match row doesn't exist yet ("" / "nil") -- finds/creates it from the
// p1Id/p2Id form values (side A = p1Id).
func (h *MatchHandler) resolveOrCreateMatch(c *web.Ctx, matchID, eventID, stage string) (string, error) {
	if matchID != "" && matchID != "nil" {
		return matchID, nil
	}
	p1, p2 := c.FormValue("p1Id"), c.FormValue("p2Id")
	if eventID == "" || p1 == "" || p2 == "" {
		return "", web.NewError(web.StatusBadRequest, "matchId or p1Id/p2Id required")
	}
	matchType := "singles"
	if t, err := h.eventRepo.GetMeta(c.Context(), eventID); err == nil {
		matchType = t.MatchType()
	}
	return h.matchRepo.FindOrCreateMatch(c.Context(), eventID, p1, p2, stage, matchType)
}

// publishScoreUpdate tells viewers about a saved score and, when it has just
// finished the match, announces the result.
//
// boardUnchanged says the caller knows the sets won did not change, so the boards
// need no rebuild for a point inside a set.
func (h *MatchHandler) publishScoreUpdate(c *web.Ctx, eventID, matchID string, wasFinished, boardUnchanged bool, updatedMatch *event.Match) {
	// Names are only spoken in the "finished" notice, so an in-progress point
	// (the common, per-point case) loads nothing but the broadcast itself.
	justFinished := !wasFinished && updatedMatch != nil && updatedMatch.Status == event.StatusFinished
	var nameA, nameB string
	if justFinished {
		if full, err := h.matchRepo.GetByID(c.Context(), matchID); err == nil {
			nameA, nameB = noticeName(full.TeamA), noticeName(full.TeamB)
		}
	}
	matchName := nameA + " vs " + nameB

	broadcastData := map[string]string{
		"tournament":   "score_updated",
		"tournamentId": eventID,
		"matchId":      matchID,
	}
	// Sets-won is all a board card shows, so tell the boards which score this is and
	// let them skip a reload when their card already matches. Only sent when the
	// caller loaded the sets, and never for team ties (their card shows rubbers).
	if m := updatedMatch; m != nil && len(m.Sets) > 0 && m.Status != event.StatusFinished && m.MatchType != "teams" && m.TeamMatchID == nil {
		broadcastData["scoreA"], broadcastData["scoreB"] = strconv.Itoa(m.ScoreA()), strconv.Itoa(m.ScoreB())
		if boardUnchanged {
			broadcastData[keepBoardsKey] = "1"
		}
	}
	if updatedMatch != nil && updatedMatch.Status == event.StatusFinished {
		broadcastData["matchStatus"] = string(event.StatusFinished)
		if justFinished {
			winStr := resultText(c, updatedMatch.WinnerTeam, nameA, nameB, matchName)
			broadcastData["message"] = fmt.Sprintf(msg(c, "msg.finished_result"), winStr)
		}
	}

	h.broadcastToTournamentOrEvent(c, eventID, broadcastData)

	if justFinished {
		h.announceGroupStageFinished(c, eventID, updatedMatch.Stage)
	}

	if justFinished && h.broadcastPushUC != nil {
		winStr := broadcastData["message"]    // "Match finished: nameA defeated nameB"
		title := msg(c, "msg.match_finished") // read before the goroutine: c is reused
		sendPushAsync(h.broadcastPushUC, notification.PushMessage{
			Title: title,
			Body:  winStr,
			URL:   "/events/" + eventID + "/tv",
		})
	}
}

// announceGroupStageFinished tells the boards when the match that just finished
// was the last of the group stage. One count query, only for group matches.
func (h *MatchHandler) announceGroupStageFinished(c *web.Ctx, eventID, stage string) {
	if stage != "group" {
		return
	}
	if done, err := h.matchRepo.GroupStageFinished(c.Context(), eventID); err == nil && done {
		h.broadcastToTournamentOrEvent(c, eventID, map[string]string{"event": "group_stage_finished"})
	}
}

// renderTeamMatchForm re-renders the team match score form into the modal without a page reload.
func (h *MatchHandler) renderTeamMatchForm(c *web.Ctx, matchID, eventID, stage string) error {
	return h.renderTeamMatchFormInternal(c, matchID, eventID, stage, "admin/partials/team-match-score-form")
}

func (h *MatchHandler) renderTeamMatchFormInternal(c *web.Ctx, matchID, eventID, stage string, templateName string) error {
	view, err := h.teamMatchFormViewUC.Execute(c.Context(), matchID, eventID, stage)
	if err != nil {
		return ErrorHandler(err)
	}

	lang := getLang(c)
	return c.Render(templateName, web.Map{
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

// squadFromForm reads one team's squad selects (side "a" or "b"); the use case
// decides which of them its format requires.
func squadFromForm(c *web.Ctx, side string) (squad [4]string) {
	for i := range squad {
		squad[i] = c.FormValue(fmt.Sprintf("squad_%s_p%d", side, i+1))
	}
	return squad
}

// scoresFromPairs joins the split scores[]_a / scores[]_b number inputs into
// "A-B" per set, skipping sets with a side left empty.
func scoresFromPairs(c *web.Ctx) []string {
	var scores []string
	as := c.Request().PostArgs().PeekMulti("scores[]_a")
	bs := c.Request().PostArgs().PeekMulti("scores[]_b")
	for i := 0; i < len(as) && i < len(bs); i++ {
		if a, b := string(as[i]), string(bs[i]); a != "" && b != "" {
			scores = append(scores, a+"-"+b)
		}
	}
	return scores
}

// formTable reads the submitted tableNumber; nil when absent or not a number.
func formTable(c *web.Ctx) *int {
	if n, err := strconv.Atoi(c.FormValue("tableNumber")); err == nil {
		return &n
	}
	return nil
}
