package handler

import (
	"sync"
	accountApp "table-tennis-backend/internal/application/account"
	"table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/leaderboard"
	"table-tennis-backend/internal/application/match"
	"table-tennis-backend/internal/application/player"
	"table-tennis-backend/internal/domain/dashboard"
	divisionDomain "table-tennis-backend/internal/domain/division"
	matchDomain "table-tennis-backend/internal/domain/event"

	"github.com/gofiber/fiber/v2"
	eventUC "table-tennis-backend/internal/application/tournament"
)

type AdminHandler struct {
	playerUC       *player.RegisterPlayerUseCase
	tournamentUC   *event.CreateTournamentUseCase
	matchCreate    *match.CreateMatchUseCase
	matchList      *match.GetMatchesUseCase
	leaderboard    *leaderboard.GetLeaderboardUseCase
	getTournaments *event.GetTournamentsUseCase
	divisionUC     *division.DivisionUseCase
	eventGetAll    *eventUC.GetAllEventsUseCase
	stats          dashboard.Repository

	// getPendingClaimsUC/approveClaimUC/rejectClaimUC are optional: nil in
	// older callers/tests just leaves the player-claim review queue empty
	// and its actions unavailable. See WithClaimReviewUseCases.
	getPendingClaimsUC *accountApp.GetPendingPlayerClaimsUseCase
	approveClaimUC     *accountApp.ApprovePlayerClaimUseCase
	rejectClaimUC      *accountApp.RejectPlayerClaimUseCase
}

// WithClaimReviewUseCases wires the admin player-claim review queue into an
// already-constructed AdminHandler, same rationale as the other With*
// setters in this package — every existing call site keeps compiling
// unchanged.
func (h *AdminHandler) WithClaimReviewUseCases(getPending *accountApp.GetPendingPlayerClaimsUseCase, approve *accountApp.ApprovePlayerClaimUseCase, reject *accountApp.RejectPlayerClaimUseCase) *AdminHandler {
	h.getPendingClaimsUC = getPending
	h.approveClaimUC = approve
	h.rejectClaimUC = reject
	return h
}

func NewAdminHandler(
	p *player.RegisterPlayerUseCase,
	t *event.CreateTournamentUseCase,
	mc *match.CreateMatchUseCase,
	ml *match.GetMatchesUseCase,
	l *leaderboard.GetLeaderboardUseCase,
	gt *event.GetTournamentsUseCase,
	duc *division.DivisionUseCase,
	ega *eventUC.GetAllEventsUseCase,
	stats dashboard.Repository,
) *AdminHandler {
	return &AdminHandler{
		playerUC:       p,
		tournamentUC:   t,
		matchCreate:    mc,
		matchList:      ml,
		leaderboard:    l,
		getTournaments: gt,
		divisionUC:     duc,
		eventGetAll:    ega,
		stats:          stats,
	}
}

func (h *AdminHandler) Dashboard(c *fiber.Ctx) error {
	var (
		wg          sync.WaitGroup
		tournaments any
		divisions   any
		stats       dashboard.Stats
	)
	wg.Go(func() { tournaments, _ = h.eventGetAll.Execute(c.Context()) })
	wg.Go(func() { divisions, _ = h.divisionUC.GetAll(c.Context()) })
	wg.Go(func() { stats, _ = h.stats.GetStats(c.Context()) })
	wg.Wait()

	return c.Render("admin/dashboard", merge(tMap(getLang(c)), fiber.Map{
		"Tournaments": tournaments,
		"PlayerCount": stats.TotalPlayers,
		"Divisions":   divisions,
	}), "layouts/admin")
}

func (h *AdminHandler) Players(c *fiber.Ctx) error {
	// Three independent reads, run together. Players come from the leaderboard,
	// which already lists them.
	var wg sync.WaitGroup
	var activeTournaments []any
	wg.Go(func() {
		events, err := h.getTournaments.Execute(c.Context())
		if err != nil {
			return
		}
		for _, t := range events {
			if t.Status != matchDomain.StatusFinished {
				activeTournaments = append(activeTournaments, t)
			}
		}
	})
	var pendingClaims []accountApp.PendingClaim
	if h.getPendingClaimsUC != nil {
		wg.Go(func() { pendingClaims, _ = h.getPendingClaimsUC.Execute(c.Context()) })
	}
	board, err := h.leaderboard.ExecuteSingles(c.Context())
	wg.Wait()
	if err != nil {
		return c.Status(500).SendString(err.Error())
	}

	shown, next := pageOf(c, "/players/search", board)
	lang := getLang(c)
	return c.Render("admin/players", merge(tMap(lang), fiber.Map{
		"Players":       shown,
		"Next":          next,
		"Events":        activeTournaments,
		"PendingClaims": pendingClaims,
	}), "layouts/admin")
}

// ApproveClaim approves a pending player-claim, linking the claiming account
// as the player's guardian.
func (h *AdminHandler) ApproveClaim(c *fiber.Ctx) error {
	if h.approveClaimUC == nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.not_available"))
	}
	if err := h.approveClaimUC.Execute(c.Context(), c.Params("id")); err != nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", err.Error())
	}
	return c.SendStatus(fiber.StatusOK)
}

// RejectClaim rejects a pending player-claim without linking any account.
func (h *AdminHandler) RejectClaim(c *fiber.Ctx) error {
	if h.rejectClaimUC == nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.not_available"))
	}
	if err := h.rejectClaimUC.Execute(c.Context(), c.Params("id")); err != nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", err.Error())
	}
	return c.SendStatus(fiber.StatusOK)
}

func (h *AdminHandler) Tournaments(c *fiber.Ctx) error {
	tournaments, _ := h.eventGetAll.Execute(c.Context())
	return c.Render("admin/tournaments", merge(tMap(getLang(c)), fiber.Map{
		"Tournaments": tournaments,
	}), "layouts/admin")
}

// TournamentForm is the create-tournament form, loaded when its dialog opens.
func (h *AdminHandler) TournamentForm(c *fiber.Ctx) error {
	type result struct {
		divisions  any
		players    any
		standalone any
	}
	var res result
	var wg sync.WaitGroup
	wg.Add(3)

	go func() {
		defer wg.Done()
		d, _ := h.divisionUC.GetAll(c.Context())
		res.divisions = d
	}()
	go func() {
		defer wg.Done()
		p, _ := h.leaderboard.ExecuteSingles(c.Context())
		res.players = p
	}()
	go func() {
		defer wg.Done()
		t, _ := h.getTournaments.Execute(c.Context())
		var sa []any
		// We use type assertion since it returns []*tournamentDomain.Event
		for _, tourney := range t {
			if tourney.TournamentID == nil || *tourney.TournamentID == "" {
				sa = append(sa, tourney)
			}
		}
		res.standalone = sa
	}()
	wg.Wait()

	lang := getLang(c)
	return c.Render("admin/partials/tournament-create-form", merge(tMap(lang), fiber.Map{
		"Divisions":  res.divisions,
		"Players":    res.players,
		"Standalone": res.standalone,
	}))
}
func (h *AdminHandler) Divisions(c *fiber.Ctx) error {
	divisions, err := h.divisionUC.GetAll(c.Context())
	if err != nil {
		return c.Status(500).SendString(err.Error())
	}
	lang := getLang(c)
	return c.Render("admin/divisions", merge(tMap(lang), fiber.Map{
		"Divisions": divisions,
	}), "layouts/admin")
}

// NewPlayerField returns an empty player field row for inline new-player entry in event creation.
func (h *AdminHandler) NewPlayerField(c *fiber.Ctx) error {
	lang := getLang(c)
	return c.Render("admin/partials/new-player-field", tMap(lang))
}

// CloseModal returns an empty response so HTMX can clear the modal root container.
func (h *AdminHandler) CloseModal(c *fiber.Ctx) error {
	return c.SendString("")
}

func (h *AdminHandler) DivisionSelect(c *fiber.Ctx) error {
	skipElo := c.Query("skipElo") == "true"
	if skipElo {
		return c.SendString("")
	}
	divisions, err := h.divisionUC.GetAll(c.Context())
	if err != nil {
		return c.Status(500).SendString(err.Error())
	}

	// New tournaments can only be created against gender-specific division
	// bands (or no division at all, via the "none" option hardcoded in the
	// template) -- the old gender-agnostic bands (Champion/First/Second/
	// Third/Fourth) are retired from selection for new tournaments, but are
	// intentionally NOT deleted from the divisions table: bracket rendering
	// for every existing tournament still built against them looks them up
	// by name (see bracket.BuildBracket), so removing the rows would break
	// those tournaments' displays.
	selectable := divisionDomain.OnlyGendered(divisions)

	lang := getLang(c)
	return c.Render("admin/partials/division-select-options", merge(tMap(lang), fiber.Map{
		"Divisions": selectable,
	}))
}

// PlayerOptions fills a player <select> when its dialog is first opened.
func (h *AdminHandler) PlayerOptions(c *fiber.Ctx) error {
	players, err := h.leaderboard.ExecuteSingles(c.Context())
	if err != nil {
		return ErrorHandler(err)
	}
	return c.Render("admin/partials/player-options", fiber.Map{"Players": players})
}
