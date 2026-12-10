package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"

	"table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/leaderboard"
	apptournament "table-tennis-backend/internal/application/tournament"
	"table-tennis-backend/internal/domain/errs"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/interfaces/http/i18n"
)

type EventHandler struct {
	createUC               *event.CreateEventUseCase
	getByID                *event.GetEventByIDUseCase
	updateUC               *event.UpdateEventUseCase
	deleteUC               *event.DeleteEventUseCase
	leaderboardUC          *leaderboard.GetLeaderboardUseCase
	divisionUC             *division.DivisionUseCase
	finishUC               *event.FinishEventUseCase
	exportUC               *event.ExportTournamentReportUseCase
	exportPdfUC            *event.ExportTournamentPdfUseCase
	movePlayerUC           *event.MovePlayerUseCase
	createTeamUC           *event.CreateTeamUseCase
	deleteTeamUC           *event.DeleteTeamUseCase
	assignPlayerToTeamUC   *event.AssignPlayerToTeamUseCase
	removePlayerFromTeamUC *event.RemovePlayerFromTeamUseCase
	getTournamentsUC       *event.GetEventsUseCase
	getOccupiedTablesUC    *event.GetOccupiedTablesUseCase
	regenerateSeedsUC      *event.RegenerateGroupSeedsUseCase
	updateParticipantEloUC *event.UpdateParticipantEloBeforeUseCase
	removeParticipantUC    *event.RemoveParticipantUseCase
	saveKnockoutSeedsUC    *event.SaveKnockoutSeedsUseCase
	toggleSeedingLockUC    *event.ToggleSeedingLockUseCase
	addGroupUC             *event.AddGroupUseCase
	recalculateEloUC       *event.RecalculateEventEloUseCase
	startKnockoutUC        *event.StartKnockoutStageUseCase
	getDetailViewUC        *event.GetEventDetailViewUseCase
	getPublicDetailViewUC  *event.GetPublicEventDetailViewUseCase
	tvDashboardUC          *event.GetPublicTVDashboardViewUseCase
	boardViewUC            *event.GetBoardViewUseCase
	editFormViewUC         *event.GetEditFormViewUseCase
	inactivityDecayUC      *apptournament.ApplyInactivityDecayUseCase
	forfeitParticipantUC   *event.ForfeitParticipantUseCase
}

// WithForfeitParticipant wires the "forfeit all matches" action.
func (h *EventHandler) WithForfeitParticipant(uc *event.ForfeitParticipantUseCase) *EventHandler {
	h.forfeitParticipantUC = uc
	return h
}

// WithInactivityDecay wires the optional inactivity-decay pass, run after an
// event finishes on the chance it's the last child event of its parent
// tournament. Left unset, Finish just skips it.
func (h *EventHandler) WithInactivityDecay(uc *apptournament.ApplyInactivityDecayUseCase) *EventHandler {
	h.inactivityDecayUC = uc
	return h
}

func NewEventHandler(
	createUC *event.CreateEventUseCase,
	getByID *event.GetEventByIDUseCase,
	updateUC *event.UpdateEventUseCase,
	deleteUC *event.DeleteEventUseCase,
	leaderboardUC *leaderboard.GetLeaderboardUseCase,
	divisionUC *division.DivisionUseCase,
	finishUC *event.FinishEventUseCase,
	exportUC *event.ExportTournamentReportUseCase,
	exportPdfUC *event.ExportTournamentPdfUseCase,
	movePlayerUC *event.MovePlayerUseCase,
	createTeamUC *event.CreateTeamUseCase,
	deleteTeamUC *event.DeleteTeamUseCase,
	assignPlayerToTeamUC *event.AssignPlayerToTeamUseCase,
	removePlayerFromTeamUC *event.RemovePlayerFromTeamUseCase,
	getTournamentsUC *event.GetEventsUseCase,
	getOccupiedTablesUC *event.GetOccupiedTablesUseCase,
	regenerateSeedsUC *event.RegenerateGroupSeedsUseCase,
	updateParticipantEloUC *event.UpdateParticipantEloBeforeUseCase,
	removeParticipantUC *event.RemoveParticipantUseCase,
	saveKnockoutSeedsUC *event.SaveKnockoutSeedsUseCase,
	toggleSeedingLockUC *event.ToggleSeedingLockUseCase,
	addGroupUC *event.AddGroupUseCase,
	recalculateEloUC *event.RecalculateEventEloUseCase,
	startKnockoutUC *event.StartKnockoutStageUseCase,
	getDetailViewUC *event.GetEventDetailViewUseCase,
	getPublicDetailViewUC *event.GetPublicEventDetailViewUseCase,
	tvDashboardUC *event.GetPublicTVDashboardViewUseCase,
	boardViewUC *event.GetBoardViewUseCase,
	editFormViewUC *event.GetEditFormViewUseCase,
) *EventHandler {
	return &EventHandler{
		createUC:               createUC,
		getByID:                getByID,
		updateUC:               updateUC,
		deleteUC:               deleteUC,
		leaderboardUC:          leaderboardUC,
		divisionUC:             divisionUC,
		finishUC:               finishUC,
		exportUC:               exportUC,
		exportPdfUC:            exportPdfUC,
		movePlayerUC:           movePlayerUC,
		createTeamUC:           createTeamUC,
		deleteTeamUC:           deleteTeamUC,
		assignPlayerToTeamUC:   assignPlayerToTeamUC,
		removePlayerFromTeamUC: removePlayerFromTeamUC,
		getTournamentsUC:       getTournamentsUC,
		getOccupiedTablesUC:    getOccupiedTablesUC,
		regenerateSeedsUC:      regenerateSeedsUC,
		updateParticipantEloUC: updateParticipantEloUC,
		removeParticipantUC:    removeParticipantUC,
		saveKnockoutSeedsUC:    saveKnockoutSeedsUC,
		toggleSeedingLockUC:    toggleSeedingLockUC,
		addGroupUC:             addGroupUC,
		recalculateEloUC:       recalculateEloUC,
		startKnockoutUC:        startKnockoutUC,
		getDetailViewUC:        getDetailViewUC,
		getPublicDetailViewUC:  getPublicDetailViewUC,
		tvDashboardUC:          tvDashboardUC,
		boardViewUC:            boardViewUC,
		editFormViewUC:         editFormViewUC,
	}
}

func (h *EventHandler) StartKnockout(c *web.Ctx) error {
	tournamentID := c.Params("id")
	divID := c.Params("divId")

	err := h.startKnockoutUC.Execute(c.Context(), tournamentID, divID)
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	c.Set("HX-Trigger", `{"show-toast": {"message": `+strconv.QuoteToASCII(msg(c, "msg.knockout_created"))+`, "type": "success"}, "reload-bracket": true}`)
	return c.SendString("")
}

func (h *EventHandler) Create(c *web.Ctx) error {
	cmd, err := parseCreateEventCommand(c)
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	t, err := h.createUC.Execute(c.Context(), cmd)
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	lang := getLang(c)
	return c.Render("admin/partials/event-row", merge(tMap(lang), web.Map{"Event": t}))
}

func (h *EventHandler) Detail(c *web.Ctx) error {
	id := c.Params("id")
	statusFilter := c.Query("status", "all")
	playerSearch := c.Query("player_search", "")

	lang := getLang(c)
	view, err := h.getDetailViewUC.Execute(c.Context(), id, statusFilter, playerSearch, i18n.PrecomputedMaps[lang])
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	return c.Render("admin/event-detail", merge(tMap(lang), web.Map{
		"Event":            view.Event,
		"Players":          view.Players,
		"Divisions":        view.Divisions,
		"BracketViewModel": view.BracketViewModel,
		// Sent only when the bracket container asks for it, on scroll or update.
		"ShowBracket":           strings.HasSuffix(c.Get("HX-Target"), "#bracket-container"),
		"AvailableParticipants": view.AvailableParticipants,
		"StatusFilter":          statusFilter,
		"PlayerSearch":          playerSearch,
		"PlayerPins":            view.PlayerPins,
		"Officials":             view.Officials,
		"ParticipantRows":       view.ParticipantRows,
	}), "layouts/admin")
}

func (h *EventHandler) AddOfficial(c *web.Ctx) error {
	tournamentID := c.Params("id")
	var body struct {
		PlayerID string `form:"playerId"`
	}
	if err := c.BodyParser(&body); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if err := h.getByID.AddOfficial(c.Context(), tournamentID, body.PlayerID); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if c.Get("HX-Request") != "" {
		c.Set("HX-Refresh", "true")
		return c.SendStatus(web.StatusOK)
	}
	return c.Redirect(fmt.Sprintf("/admin/events/%s", tournamentID))
}

func (h *EventHandler) RemoveOfficial(c *web.Ctx) error {
	tournamentID := c.Params("id")
	playerID := c.Params("playerId")
	if err := h.getByID.RemoveOfficial(c.Context(), tournamentID, playerID); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if c.Get("HX-Request") != "" {
		c.Set("HX-Refresh", "true")
		return c.SendStatus(web.StatusOK)
	}
	return c.Redirect(fmt.Sprintf("/admin/events/%s", tournamentID))
}

func (h *EventHandler) RemoveParticipant(c *web.Ctx) error {
	tournamentID := c.Params("id")
	playerID := c.Params("playerId")
	if err := h.removeParticipantUC.Execute(c.Context(), tournamentID, playerID); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	// ?redistribute=true re-deals every group without the removed player;
	// by default the other groups stay exactly as they are.
	if c.QueryBool("redistribute") {
		if err := h.regenerateSeedsUC.Execute(c.Context(), tournamentID); err != nil {
			return ErrorHandler(fmt.Errorf("player removed, but groups were not redistributed: %w", err))
		}
	}
	if c.Get("HX-Request") != "" {
		c.Set("HX-Refresh", "true")
		return c.SendStatus(web.StatusOK)
	}
	return c.Redirect(fmt.Sprintf("/admin/events/%s", tournamentID))
}

func (h *EventHandler) ShowEditForm(c *web.Ctx) error {
	id := c.Params("id")
	view, err := h.editFormViewUC.Execute(c.Context(), id)
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	lang := getLang(c)
	return c.Render("admin/partials/event-edit-form", merge(tMap(lang), web.Map{
		"Event":     view.Event,
		"Players":   view.Players,
		"Divisions": view.Divisions,
	}))
}

func (h *EventHandler) Update(c *web.Ctx) error {
	cmd, err := parseUpdateEventCommand(c)
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	t, err := h.updateUC.Execute(c.Context(), cmd)
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	if c.Get("HX-Request") != "" {
		c.Set("HX-Refresh", "true")
		return c.SendStatus(web.StatusOK)
	}
	lang := getLang(c)
	return c.Render("admin/partials/event-row", merge(tMap(lang), web.Map{"Event": t}))
}

func (h *EventHandler) Delete(c *web.Ctx) error {
	id := c.Params("id")
	if err := h.deleteUC.Execute(c.Context(), id); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if c.Get("HX-Request") != "" {
		// HX-Current-URL is the full URL, so match on the path suffix.
		if strings.HasSuffix(c.Get("HX-Current-URL"), "/admin/events/"+id) {
			c.Set("HX-Redirect", "/admin/tournaments")
		}
		return c.SendString("")
	}
	return c.SendString("")
}

func (h *EventHandler) Finish(c *web.Ctx) error {
	idStr := c.Params("id")
	if err := h.finishUC.Execute(c.Context(), idStr); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		var unplayed *event.UnplayedMatchError
		if errors.As(err, &unplayed) {
			err = errs.Invalid("%s: %s vs %s", msg(c, "msg.unplayed_match"), unplayed.PlayerA, unplayed.PlayerB)
		}
		return ErrorHandler(err)
	}
	defer invalidateLeaderboard() // finishing writes Elo, including the decay below
	if h.inactivityDecayUC != nil {
		if ev, err := h.getByID.Execute(c.Context(), idStr); err == nil {
			// Best-effort: a failure here shouldn't undo the event having
			// finished, so it's logged rather than surfaced to the caller.
			if err := h.inactivityDecayUC.ExecuteForEvent(c.Context(), ev.TournamentID); err != nil {
				slog.Warn("inactivity decay failed", "err", err)
			}
		}
	}
	if c.Get("HX-Request") != "" {
		c.Set("HX-Refresh", "true")
		return c.SendStatus(web.StatusOK)
	}
	return c.JSON(web.Map{"status": eventdomain.StatusFinished})
}

func (h *EventHandler) RegenerateGroupSeeds(c *web.Ctx) error {
	idStr := c.Params("id")
	if err := h.regenerateSeedsUC.Execute(c.Context(), idStr); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if c.Get("HX-Request") != "" {
		c.Set("HX-Trigger", "reload-bracket, reload-matches")
		return c.SendStatus(web.StatusOK)
	}
	return c.JSON(web.Map{"status": "regenerated"})
}

func (h *EventHandler) UpdateParticipantEloBefore(c *web.Ctx) error {
	idStr := c.Params("id")
	var body struct {
		PlayerID   string `form:"playerId"`
		SinglesElo int16  `form:"singlesElo"`
		DoublesElo int16  `form:"doublesElo"`
	}
	if err := c.BodyParser(&body); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if body.PlayerID == "" {
		return web.NewError(web.StatusBadRequest, "playerId is required")
	}
	defer invalidateLeaderboard()
	if err := h.updateParticipantEloUC.Execute(c.Context(), idStr, body.PlayerID, body.SinglesElo, body.DoublesElo); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if c.Get("HX-Request") != "" {
		c.Set("HX-Trigger", "reload-bracket, reload-matches")
		return c.SendStatus(web.StatusOK)
	}
	return c.JSON(web.Map{"status": "updated"})
}

func (h *EventHandler) Export(c *web.Ctx) error {
	idStr := c.Params("id")
	csvBytes, err := h.exportUC.Execute(c.Context(), idStr)
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	c.Set("Content-Type", "text/csv")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"event_report_%s.csv\"", idStr))
	return c.Send(csvBytes)
}

func (h *EventHandler) ExportPDF(c *web.Ctx) error {
	idStr := c.Params("id")
	pdfBytes, err := h.exportPdfUC.Execute(c.Context(), idStr, getLang(c))
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"event_report_%s.pdf\"", idStr))
	return c.Send(pdfBytes)
}

func (h *EventHandler) MovePlayer(c *web.Ctx) error {
	id := c.Params("id")
	var body struct {
		PlayerID      string `json:"playerId" form:"playerId"`
		TargetGroupID string `json:"targetGroupId" form:"targetGroupId"`
		TargetIndex   *int   `json:"targetIndex" form:"targetIndex"`
	}
	if err := c.BodyParser(&body); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	targetIndex := -1
	if body.TargetIndex != nil {
		targetIndex = *body.TargetIndex
	}

	if err := h.movePlayerUC.Execute(c.Context(), id, body.PlayerID, body.TargetGroupID, targetIndex); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	if c.Get("HX-Request") != "" {
		c.Set("HX-Trigger", "reload-bracket, reload-matches")
		return c.SendStatus(web.StatusOK)
	}
	return c.SendString("OK")
}

// UnassignPlayer removes one player from their group (back to the unassigned tray).
func (h *EventHandler) UnassignPlayer(c *web.Ctx) error {
	if err := h.movePlayerUC.Unassign(c.Context(), c.Params("id"), c.Params("playerId")); err != nil {
		return ErrorHandler(err)
	}
	c.Set("HX-Refresh", "true")
	return c.SendStatus(web.StatusOK)
}

// ForfeitParticipant records a walkover loss for every undecided match of a player/team.
func (h *EventHandler) ForfeitParticipant(c *web.Ctx) error {
	if err := h.forfeitParticipantUC.Execute(c.Context(), c.Params("id"), c.Params("playerId")); err != nil {
		return ErrorHandler(err)
	}
	c.Set("HX-Refresh", "true")
	return c.SendStatus(web.StatusOK)
}

func (h *EventHandler) SaveKnockoutSeeds(c *web.Ctx) error {
	id := c.Params("id")
	var body struct {
		DivID     string `json:"divId" form:"divId"`
		PlayerIDs string `json:"playerIds" form:"playerIds"`
	}
	if err := c.BodyParser(&body); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	if err := h.saveKnockoutSeedsUC.Execute(c.Context(), id, body.DivID, body.PlayerIDs); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	if c.Get("HX-Request") != "" {
		c.Set("HX-Trigger", "reload-bracket, reload-matches")
		return c.SendStatus(web.StatusOK)
	}
	return c.SendString("OK")
}

func (h *EventHandler) AddGroup(c *web.Ctx) error {
	id := c.Params("id")
	var body struct {
		DivisionName string `json:"divisionName" form:"divisionName"`
	}
	if err := c.BodyParser(&body); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	if err := h.addGroupUC.Execute(c.Context(), id, body.DivisionName); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	if c.Get("HX-Request") != "" {
		c.Set("HX-Trigger", "reload-bracket, reload-matches")
		return c.SendStatus(web.StatusOK)
	}
	return c.SendString("OK")
}

func (h *EventHandler) CreateTeam(c *web.Ctx) error {
	tournamentID := c.Params("id")
	var body struct {
		Name string `form:"name"`
	}
	if err := c.BodyParser(&body); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if _, err := h.createTeamUC.Execute(c.Context(), tournamentID, body.Name); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if c.Get("HX-Request") != "" {
		c.Set("HX-Refresh", "true")
		return c.SendStatus(web.StatusOK)
	}
	return c.Redirect(fmt.Sprintf("/admin/events/%s", tournamentID))
}

func (h *EventHandler) DeleteTeam(c *web.Ctx) error {
	tournamentID := c.Params("id")
	teamID := c.Params("teamId")
	if err := h.deleteTeamUC.Execute(c.Context(), teamID); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if c.Get("HX-Request") != "" {
		c.Set("HX-Refresh", "true")
		return c.SendStatus(web.StatusOK)
	}
	return c.Redirect(fmt.Sprintf("/admin/events/%s", tournamentID))
}

func (h *EventHandler) AssignPlayerToTeam(c *web.Ctx) error {
	tournamentID := c.Params("id")
	teamID := c.Params("teamId")
	var body struct {
		PlayerID string `form:"playerId"`
	}
	if err := c.BodyParser(&body); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if err := h.assignPlayerToTeamUC.Execute(c.Context(), teamID, body.PlayerID); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if c.Get("HX-Request") != "" {
		c.Set("HX-Refresh", "true")
		return c.SendStatus(web.StatusOK)
	}
	return c.Redirect(fmt.Sprintf("/admin/events/%s", tournamentID))
}

func (h *EventHandler) RemovePlayerFromTeam(c *web.Ctx) error {
	tournamentID := c.Params("id")
	teamID := c.Params("teamId")
	playerID := c.Params("playerId")
	if err := h.removePlayerFromTeamUC.Execute(c.Context(), teamID, playerID); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if c.Get("HX-Request") != "" {
		c.Set("HX-Refresh", "true")
		return c.SendStatus(web.StatusOK)
	}
	return c.Redirect(fmt.Sprintf("/admin/events/%s", tournamentID))
}

func (h *EventHandler) PublicList(c *web.Ctx) error {
	lang := getLang(c)
	events, err := h.getTournamentsUC.Execute(c.Context())
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	return c.Render("public/events", merge(tMap(lang), web.Map{
		"Events":       events,
		"Type":         "Events",
		"OGImage":      c.BaseURL() + "/open_tdm.jpeg",
		"Title":        "Events",
		"CanonicalURL": c.BaseURL() + c.Path(),
	}), "layouts/public")
}

// PublicRedirectToTournament sends old per-category public links (/events/:id) to
// the parent tournament page; the category bracket itself now lives at /categories/:id.
func (h *EventHandler) PublicRedirectToTournament(c *web.Ctx) error {
	id := c.Params("id")
	ev, err := h.getByID.Execute(c.Context(), id)
	if err != nil {
		return ErrorHandler(err)
	}
	if ev.TournamentID == nil {
		return h.PublicDetail(c)
	}
	return c.Redirect("/tournaments/" + *ev.TournamentID)
}

// publicDetailViews shares built public event pages between simultaneous viewers.
var publicDetailViews = event.NewBoardCache[*event.PublicEventDetailView]()

// cacheablePublicDetail limits caching to the few filter values a real page
// uses, so arbitrary search text cannot fill the cache with one-off keys.
func cacheablePublicDetail(statusFilter, playerSearch string) bool {
	if playerSearch != "" {
		return false
	}
	switch statusFilter {
	case "all", "scheduled", "in_progress", "finished":
		return true
	}
	return false
}

func (h *EventHandler) PublicDetail(c *web.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")
	statusFilter := c.Query("status", "all")
	playerSearch := c.Query("player_search", "")
	canonicalURL := c.BaseURL() + c.Path()
	tmap, _ := c.Locals("T").(map[string]string)

	build := func() (*event.PublicEventDetailView, error) {
		return h.getPublicDetailViewUC.Execute(
			c.Context(), id, statusFilter, playerSearch, canonicalURL, BuildBoardCards, tmap,
		)
	}
	var view *event.PublicEventDetailView
	var err error
	if cacheablePublicDetail(statusFilter, playerSearch) {
		// Many spectators open the same page at once: share one build for a
		// moment (the URL stays out of the key so a spoofed Host cannot mint keys). The key starts with the event id so a broadcast for that
		// event drops it. The view is only read after this point.
		view, err = publicDetailViews.Get(id+"|"+lang+"|"+statusFilter, build)
	} else {
		view, err = build()
	}
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	return c.Render("public/event-detail", merge(tMap(lang), web.Map{
		"Event":            view.Event,
		"Divisions":        view.Divisions,
		"BracketViewModel": view.BracketViewModel,
		"ParticipantRows":  view.ParticipantRows,
		"Type":             "Events",
		"StatusFilter":     statusFilter,
		"PlayerSearch":     playerSearch,
		"RefereeNames":     view.RefereeNames,
		"CanonicalURL":     canonicalURL,
		"OGImage":          c.BaseURL() + "/open_tdm.jpeg",
		"JSONLD":           view.JSONLD,
		"Title":            view.Event.Name,
		"Description":      fmt.Sprintf("%s Event. Register and view live bracket.", view.Event.Name),
	}), "layouts/public")
}

func (h *EventHandler) PublicTVDashboard(c *web.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")
	playerSearch := c.Query("player_search", "")
	tmap, _ := c.Locals("T").(map[string]string)

	view, err := h.tvDashboardUC.Execute(c.Context(), id, playerSearch, BuildBoardCards, tmap)
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}

	tables := event.BuildTableVMs(view.Event, "", h.getOccupiedTables(c.Context(), view.Event))

	return c.Render("public/tv-dashboard", merge(tMap(lang), web.Map{
		"Event":            view.Event,
		"Divisions":        view.Divisions,
		"BracketViewModel": view.BracketViewModel,
		"Scheduled":        view.Scheduled,
		"InProgress":       view.InProgress,
		"Finished":         view.Finished,
		"Tables":           tables,
	})) // No layout for TV
}

// TableVM is a view model for a table's status. Defined in application/event/board_helpers.go.
// This alias keeps templates working without change.
type TableVM = event.TableVM

func (h *EventHandler) getOccupiedTables(ctx context.Context, t *eventdomain.Event) []int {
	occupiedList, _ := h.getOccupiedTablesUC.Execute(ctx, t)
	return occupiedList
}

// BuildBoardCards delegates to the application layer so every board shares one implementation.
var BuildBoardCards = event.BuildBoardCards

func (h *EventHandler) Board(c *web.Ctx) error {
	filter := boardFilter(c)
	view, err := h.boardViewUC.Execute(c.Context(), c.Params("id"), filter)
	if err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	return c.Render("admin/event-board", merge(h.boardData(c, view), boardFilterData(filter, view.AllDivs, nil, view.AllStages)), "layouts/admin")
}

// boardData is what the board page and its refreshed columns both show.
func (h *EventHandler) boardData(c *web.Ctx, view *event.BoardView) web.Map {
	tables := event.BuildTableVMs(view.Event, "", h.getOccupiedTables(c.Context(), view.Event))
	return merge(tMap(getLang(c)), web.Map{
		"Event":          view.Event,
		"View":           boardView(c),
		"ParentID":       ptrOrEmpty(view.Event.TournamentID),
		"EventID":        view.Event.ID,
		"Scheduled":      view.Scheduled,
		"ScheduledAll":   view.ScheduledAll,
		"ScheduledTotal": view.ScheduledTotal,
		"InProgress":     view.InProgress,
		"Finished":       view.Finished,
		"FinishedTotal":  view.FinishedTotal,
		"Tables":         event.WithMatches(tables, view.Running),
		"NextTable":      event.FirstFreeTable(tables),
	})
}

func (h *EventHandler) BoardColumns(c *web.Ctx) error {
	err := renderBoardColumns(c, c.Params("id"), func() (web.Map, error) {
		view, err := h.boardViewUC.Execute(c.Context(), c.Params("id"), boardFilter(c))
		if err != nil {
			return nil, err
		}
		return h.boardData(c, view), nil
	})
	if err != nil {
		return ErrorHandler(err)
	}
	return nil
}

func (h *EventHandler) ToggleSeedingLock(c *web.Ctx) error {
	id := c.Params("id")

	if err := h.toggleSeedingLockUC.Execute(c.Context(), id); err != nil {
		return c.Status(500).SendString("Failed to toggle seeding lock")
	}

	c.Set("HX-Trigger", "reload-bracket")
	return c.SendStatus(200)
}

func (h *EventHandler) RecalculateElo(c *web.Ctx) error {
	id := c.Params("id")
	defer invalidateLeaderboard()
	if err := h.recalculateEloUC.Execute(c.Context(), id); err != nil {
		slog.Error("event request failed", "path", c.Path(), "err", err)
		return ErrorHandler(err)
	}
	if c.Get("HX-Request") != "" {
		c.Set("HX-Refresh", "true")
		return c.SendStatus(web.StatusOK)
	}
	return c.JSON(web.Map{"status": "recalculated"})
}
