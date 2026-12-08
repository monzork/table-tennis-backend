package handler

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"

	accountApp "table-tennis-backend/internal/application/account"
	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/player"
	"table-tennis-backend/internal/domain/account"
	"table-tennis-backend/internal/domain/idgen"
	playerDomain "table-tennis-backend/internal/domain/player"

	"github.com/gofiber/fiber/v2"
	"github.com/xuri/excelize/v2"
)

// Uploader stores, reads and deletes files in a private bucket.
// Satisfied by internal/infrastructure/storage.SupabaseStorage.
type Uploader interface {
	Upload(ctx context.Context, path string, data io.Reader, contentType string) (string, error)
	Download(ctx context.Context, path string) ([]byte, error)
	Delete(ctx context.Context, path string) error
}

type PlayerHandler struct {
	registerPlayerUC        *player.RegisterPlayerUseCase
	updatePlayerUC          *player.UpdatePlayerUseCase
	deletePlayerUC          *player.DeletePlayerUseCase
	getPlayerByIDUC         *player.GetPlayerByIDUseCase
	searchPlayerUC          *player.SearchPlayersUseCase
	searchPlayerSelectionUC *player.SearchPlayersForSelectionUseCase
	importPlayersUC         *player.ImportPlayersUseCase
	enrollPlayerUC          *event.EnrollPlayerUseCase
	getTournamentsUC        *event.GetTournamentsUseCase
	getPlayerStatsUC        *player.GetPlayerTournamentStatsUseCase
	getEloTrendUC           *player.GetPlayerEloTrendUseCase
	// assignPlayerToAccountUC is optional: nil in older callers/tests still
	// leaves the rest of the handler fully functional, only the admin
	// link/unlink-to-account actions become unavailable.
	assignPlayerToAccountUC *accountApp.AssignPlayerToAccountUseCase
	// getPlayerRankUC is optional: nil in older callers/tests just leaves
	// the rank/place field unset on the public stats page.
	getPlayerRankUC *player.GetPlayerRankUseCase
	// setPlayerInactiveUC is optional: nil in older callers/tests just
	// leaves the admin activate/deactivate button unavailable.
	setPlayerInactiveUC *player.SetPlayerInactiveUseCase
	// Set by WithExportPlayersUseCase.
	exportPlayersUC *player.ExportPlayersUseCase
	// uploader is optional: nil in older callers/tests just leaves the
	// id_front/id_back file inputs silently ignored.
	uploader      Uploader
	sanitizePhoto playerDomain.PhotoSanitizer // set with uploader
	// idAccessLog records who views ID photos; set by WithIDAccessLog.
	idAccessLog playerDomain.IDAccessLog
}

// adminUsername is the logged-in admin, as set by middleware.Protected.
func adminUsername(c *fiber.Ctx) string {
	if name, ok := c.Locals("AdminUsername").(string); ok && name != "" {
		return name
	}
	return "unknown"
}

func (h *PlayerHandler) WithIDAccessLog(l playerDomain.IDAccessLog) *PlayerHandler {
	h.idAccessLog = l
	return h
}

// discardUploads removes photos stored by a request that then failed.
func (h *PlayerHandler) discardUploads(ctx context.Context, paths ...string) {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if err := h.uploader.Delete(ctx, p); err != nil {
			slog.Error("orphaned ID photo: delete failed", "path", p, "err", err)
		}
	}
}

func NewPlayerHandler(
	uc *player.RegisterPlayerUseCase,
	uuc *player.UpdatePlayerUseCase,
	duc *player.DeletePlayerUseCase,
	giuc *player.GetPlayerByIDUseCase,
	siuc *player.SearchPlayersUseCase,
	ssuc *player.SearchPlayersForSelectionUseCase,
	iuc *player.ImportPlayersUseCase,
	enrollUC *event.EnrollPlayerUseCase,
	gtuc *event.GetTournamentsUseCase,
	gpsuc *player.GetPlayerTournamentStatsUseCase,
	getEloTrendUC *player.GetPlayerEloTrendUseCase,
) *PlayerHandler {
	return &PlayerHandler{
		registerPlayerUC:        uc,
		updatePlayerUC:          uuc,
		deletePlayerUC:          duc,
		getPlayerByIDUC:         giuc,
		searchPlayerUC:          siuc,
		searchPlayerSelectionUC: ssuc,
		importPlayersUC:         iuc,
		enrollPlayerUC:          enrollUC,
		getTournamentsUC:        gtuc,
		getPlayerStatsUC:        gpsuc,
		getEloTrendUC:           getEloTrendUC,
	}
}

// WithAssignPlayerToAccountUseCase wires the admin-assisted player↔account
// linking use case into an already-constructed PlayerHandler. Kept as a
// setter rather than a NewPlayerHandler parameter so every existing call
// site keeps compiling unchanged.
func (h *PlayerHandler) WithAssignPlayerToAccountUseCase(uc *accountApp.AssignPlayerToAccountUseCase) *PlayerHandler {
	h.assignPlayerToAccountUC = uc
	return h
}

// WithGetPlayerRankUseCase wires the player-rank lookup into an
// already-constructed PlayerHandler, same rationale as
// WithAssignPlayerToAccountUseCase above.
func (h *PlayerHandler) WithGetPlayerRankUseCase(uc *player.GetPlayerRankUseCase) *PlayerHandler {
	h.getPlayerRankUC = uc
	return h
}

// WithUploader wires an Uploader into an already-constructed PlayerHandler,
// enabling the id_front/id_back photo upload fields on the create/edit
// player forms. Same rationale as the other With* setters above.
func (h *PlayerHandler) WithUploader(u Uploader, sanitize playerDomain.PhotoSanitizer) *PlayerHandler {
	h.sanitizePhoto = sanitize
	h.uploader = u
	return h
}

// WithSetPlayerInactiveUseCase wires the admin activate/deactivate action
// into an already-constructed PlayerHandler, same rationale as the other
// With* setters above.
func (h *PlayerHandler) WithSetPlayerInactiveUseCase(uc *player.SetPlayerInactiveUseCase) *PlayerHandler {
	h.setPlayerInactiveUC = uc
	return h
}

// uploadIDPhoto reads the multipart file at fieldName (e.g. "id_front"), if
// present, and uploads it to the "player-ids" bucket under a random name.
// Returns "" with no error when the field wasn't provided.
func (h *PlayerHandler) uploadIDPhoto(c *fiber.Ctx, fieldName string) (string, error) {
	if h.uploader == nil {
		return "", nil
	}
	fh, err := c.FormFile(fieldName)
	if err != nil {
		return "", nil
	}
	f, err := fh.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, playerDomain.MaxIDUploadBytes+1))
	if err != nil {
		return "", err
	}
	clean, err := h.sanitizePhoto(data)
	if err != nil {
		return "", err
	}
	path := fieldName + "/" + idgen.Generate() + ".jpg"
	return h.uploader.Upload(c.Context(), path, bytes.NewReader(clean), "image/jpeg")
}

func (h *PlayerHandler) Register(c *fiber.Ctx) error {
	var body struct {
		FirstName      string `json:"firstName" form:"firstName"`
		SecondName     string `json:"secondName" form:"secondName"`
		LastName       string `json:"lastName" form:"lastName"`
		SecondLastName string `json:"secondLastName" form:"secondLastName"`
		Birthdate      string `json:"birthdate" form:"birthdate"`
		Country        string `json:"country" form:"country"`
		Department     string `json:"department" form:"department"`
		Gender         string `json:"gender" form:"gender"`
		WhatsAppNumber string `json:"whatsAppNumber" form:"whatsAppNumber"`
		NationalID     string `json:"nationalID" form:"nationalID"`
		SinglesElo     int16  `json:"singlesElo" form:"singlesElo"`
		DoublesElo     int16  `json:"doublesElo" form:"doublesElo"`
		EventID        string `json:"tournamentId" form:"tournamentId"`
	}

	if err := c.BodyParser(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.invalid_request"))
	}

	idFrontURL, err := h.uploadIDPhoto(c, "id_front")
	if err != nil {
		slog.Error("failed to upload id_front photo", "err", err)
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.id_front_failed"))
	}
	idBackURL, err := h.uploadIDPhoto(c, "id_back")
	if err != nil {
		slog.Error("failed to upload id_back photo", "err", err)
		h.discardUploads(c.Context(), idFrontURL)
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.id_back_failed"))
	}

	player, err := h.registerPlayerUC.Execute(c.Context(), body.FirstName, body.SecondName, body.LastName, body.SecondLastName, body.Birthdate, body.Gender, body.Country, body.Department, body.WhatsAppNumber, body.NationalID, idFrontURL, idBackURL, body.SinglesElo, body.DoublesElo)

	if err != nil {
		h.discardUploads(c.Context(), idFrontURL, idBackURL)
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", err.Error())
	}

	if body.EventID != "" {
		if err := h.enrollPlayerUC.Execute(c.Context(), body.EventID, player.ID); err != nil {
			slog.Warn("failed to enroll newly created player into event", "playerID", player.ID, "eventID", body.EventID, "err", err)
		}
	}

	lang := getLang(c)
	return c.Render("admin/partials/player-row", merge(tMap(lang), fiber.Map{"Player": player}))
}

func (h *PlayerHandler) Update(c *fiber.Ctx) error {
	id := c.Params("id")
	var body struct {
		FirstName      string `json:"firstName" form:"firstName"`
		SecondName     string `json:"secondName" form:"secondName"`
		LastName       string `json:"lastName" form:"lastName"`
		SecondLastName string `json:"secondLastName" form:"secondLastName"`
		Birthdate      string `json:"birthdate" form:"birthdate"`
		Country        string `json:"country" form:"country"`
		Department     string `json:"department" form:"department"`
		Gender         string `json:"gender" form:"gender"`
		WhatsAppNumber string `json:"whatsAppNumber" form:"whatsAppNumber"`
		NationalID     string `json:"nationalID" form:"nationalID"`
		SinglesElo     int16  `json:"singlesElo" form:"singlesElo"`
		DoublesElo     int16  `json:"doublesElo" form:"doublesElo"`
		EventID        string `json:"tournamentId" form:"tournamentId"`
	}

	if err := c.BodyParser(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.invalid_request"))
	}

	idFrontURL, err := h.uploadIDPhoto(c, "id_front")
	if err != nil {
		slog.Error("failed to upload id_front photo", "err", err)
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.id_front_failed"))
	}
	idBackURL, err := h.uploadIDPhoto(c, "id_back")
	if err != nil {
		slog.Error("failed to upload id_back photo", "err", err)
		h.discardUploads(c.Context(), idFrontURL)
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.id_back_failed"))
	}

	player, err := h.updatePlayerUC.Execute(c.Context(), id, body.FirstName, body.SecondName, body.LastName, body.SecondLastName, body.Birthdate, body.Gender, body.Country, body.Department, body.WhatsAppNumber, body.NationalID, idFrontURL, idBackURL, body.SinglesElo, body.DoublesElo)
	if err != nil {
		h.discardUploads(c.Context(), idFrontURL, idBackURL)
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", err.Error())
	}

	if body.EventID != "" {
		if err := h.enrollPlayerUC.Execute(c.Context(), body.EventID, player.ID); err != nil {
			slog.Warn("failed to enroll updated player into event", "playerID", player.ID, "eventID", body.EventID, "err", err)
		}
	}

	lang := getLang(c)
	return c.Render("admin/partials/player-row", merge(tMap(lang), fiber.Map{"Player": player}))
}

// LinkAccount lets an admin manually link a Player to a guardian Account by
// the account's email — covers both "attach an existing adult player to
// their own Google login" and "fix a mis-linked/duplicate child player,"
// since there's no real identity verification for a player to self-claim a
// record. See internal/application/account.AssignPlayerToAccountUseCase.
func (h *PlayerHandler) LinkAccount(c *fiber.Ctx) error {
	id := c.Params("id")
	var body struct {
		Email string `json:"email" form:"email"`
	}
	if err := c.BodyParser(&body); err != nil || h.assignPlayerToAccountUC == nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.invalid_request"))
	}

	if err := h.assignPlayerToAccountUC.Execute(c.Context(), id, body.Email); err != nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", err.Error())
	}

	p, err := h.getPlayerByIDUC.Execute(c.Context(), id)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", err.Error())
	}
	lang := getLang(c)
	return c.Render("admin/partials/player-row", merge(tMap(lang), fiber.Map{"Player": p}))
}

// UnlinkAccount clears a player's guardian account link, correcting a mistake.
func (h *PlayerHandler) UnlinkAccount(c *fiber.Ctx) error {
	id := c.Params("id")
	if h.assignPlayerToAccountUC == nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.not_available"))
	}
	if err := h.assignPlayerToAccountUC.Unlink(c.Context(), id); err != nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", err.Error())
	}
	p, err := h.getPlayerByIDUC.Execute(c.Context(), id)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", err.Error())
	}
	lang := getLang(c)
	return c.Render("admin/partials/player-row", merge(tMap(lang), fiber.Map{"Player": p}))
}

// Deactivate flags a player Inactive from the edit-player form — see
// application/player.SetPlayerInactiveUseCase for what that flag means and
// how it interacts with the automatic inactivity-decay pass.
func (h *PlayerHandler) Deactivate(c *fiber.Ctx) error {
	return h.setInactive(c, true)
}

// Activate clears a player's Inactive flag, undoing Deactivate (or an
// automatic decay flagging) early.
func (h *PlayerHandler) Activate(c *fiber.Ctx) error {
	return h.setInactive(c, false)
}

func (h *PlayerHandler) setInactive(c *fiber.Ctx, inactive bool) error {
	id := c.Params("id")
	if h.setPlayerInactiveUC == nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", msg(c, "msg.not_available"))
	}
	p, err := h.setPlayerInactiveUC.Execute(c.Context(), id, inactive)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", err.Error())
	}
	lang := getLang(c)
	return c.Render("admin/partials/player-row", merge(tMap(lang), fiber.Map{"Player": p}))
}

func (h *PlayerHandler) Delete(c *fiber.Ctx) error {
	id := c.Params("id")
	if err := h.deletePlayerUC.Execute(c.Context(), id); err != nil {
		return c.Status(fiber.StatusBadRequest).Render("admin/partials/error-alert", err.Error())
	}
	return c.SendStatus(fiber.StatusOK)
}

func (h *PlayerHandler) ShowEditForm(c *fiber.Ctx) error {
	id := c.Params("id")
	p, err := h.getPlayerByIDUC.Execute(c.Context(), id)
	if err != nil {
		return fiber.NewError(fiber.StatusNotFound, "Player not found")
	}

	var wg sync.WaitGroup
	var activeTournaments []any
	wg.Go(func() {
		events, _ := h.getTournamentsUC.Execute(c.Context())
		for _, t := range events {
			if t.Status != "finished" {
				activeTournaments = append(activeTournaments, t)
			}
		}
	})

	// The browser only ever gets our own admin-only URLs, never a storage link.
	var idFrontURL, idBackURL string
	if h.uploader != nil && p.IDFrontPath != "" {
		idFrontURL = "/players/" + p.ID + "/id-photo/front"
	}
	if h.uploader != nil && p.IDBackPath != "" {
		idBackURL = "/players/" + p.ID + "/id-photo/back"
	}

	var linkedAccount *account.Account
	if h.assignPlayerToAccountUC != nil && p.GuardianAccountID != nil {
		wg.Go(func() { linkedAccount, _ = h.assignPlayerToAccountUC.GetLinkedAccount(c.Context(), id) })
	}
	wg.Wait()

	lang := getLang(c)
	return c.Render("admin/partials/player-edit-form", merge(tMap(lang), fiber.Map{
		"Player":        p,
		"Events":        activeTournaments,
		"IDFrontURL":    idFrontURL,
		"IDBackURL":     idBackURL,
		"LinkedAccount": linkedAccount,
	}))
}

// IDPhoto streams one side of a player's ID through the backend, so the file is
// only reachable with an admin session. Every view is logged first.
// Route: GET /players/:id/id-photo/:side (admin only)
func (h *PlayerHandler) IDPhoto(c *fiber.Ctx) error {
	if h.uploader == nil {
		return c.SendStatus(fiber.StatusNotFound)
	}
	p, err := h.getPlayerByIDUC.Execute(c.Context(), c.Params("id"))
	if err != nil {
		return c.SendStatus(fiber.StatusNotFound)
	}
	var path string
	switch c.Params("side") {
	case "front":
		path = p.IDFrontPath
	case "back":
		path = p.IDBackPath
	}
	if path == "" {
		return c.SendStatus(fiber.StatusNotFound)
	}
	if h.idAccessLog != nil {
		entry := playerDomain.IDAccess{AdminUsername: adminUsername(c), PlayerID: p.ID, Action: playerDomain.IDAccessView}
		if err := h.idAccessLog.Record(c.Context(), []playerDomain.IDAccess{entry}); err != nil {
			slog.Error("ID photo withheld: access log failed", "playerID", p.ID, "err", err)
			return c.SendStatus(fiber.StatusServiceUnavailable)
		}
	}
	data, err := h.uploader.Download(c.Context(), path)
	if err != nil {
		slog.Error("failed to read ID photo", "playerID", p.ID, "err", err)
		return c.SendStatus(fiber.StatusBadGateway)
	}
	// Files stored before uploads were validated could be anything: never serve
	// a non-image from our own origin.
	contentType := http.DetectContentType(data)
	switch contentType {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
	default:
		return c.SendStatus(fiber.StatusUnsupportedMediaType)
	}
	c.Set(fiber.HeaderContentType, contentType)
	c.Set(fiber.HeaderCacheControl, "private, no-store")
	c.Set(fiber.HeaderXContentTypeOptions, "nosniff")
	return c.Send(data)
}

// PublicStats renders a player's public tournament history: every tournament
// they've played in, and their per-tournament match/Elo record.
// Route: GET /players/:id/stats
func (h *PlayerHandler) PublicStats(c *fiber.Ctx) error {
	id := c.Params("id")
	lang := getLang(c)

	p, history, err := h.getPlayerStatsUC.Execute(c.Context(), id)
	if err != nil {
		return fiber.NewError(fiber.StatusNotFound, "Player not found")
	}

	singlesSVG, _ := h.getEloTrendUC.Execute(history, "singles")
	doublesSVG, _ := h.getEloTrendUC.Execute(history, "doubles")

	var singlesRank, doublesRank, totalRanked int
	if h.getPlayerRankUC != nil {
		var wg sync.WaitGroup
		wg.Go(func() { singlesRank, totalRanked, _ = h.getPlayerRankUC.Execute(c.Context(), id, "singles") })
		wg.Go(func() { doublesRank, _, _ = h.getPlayerRankUC.Execute(c.Context(), id, "doubles") })
		wg.Wait()
	}

	return c.Render("public/player-stats", merge(tMap(lang), fiber.Map{
		"Player":          p,
		"Tournaments":     history,
		"EloTrendSingles": template.HTML(singlesSVG),
		"EloTrendDoubles": template.HTML(doublesSVG),
		"SinglesRank":     singlesRank,
		"DoublesRank":     doublesRank,
		"TotalRanked":     totalRanked,
		"Type":            "Rankings",
		"CanonicalURL":    c.BaseURL() + c.Path(),
	}), "layouts/public")
}

func (h *PlayerHandler) Search(c *fiber.Ctx) error {
	query := c.Query("q")
	players, err := h.searchPlayerUC.Execute(c.Context(), query)
	if err != nil {
		return ErrorHandler(err)
	}
	lang := getLang(c)
	shown, next := pageOf(c, c.Path(), players)
	return c.Render("admin/partials/player-list-rows", merge(tMap(lang), fiber.Map{
		"Players": shown,
		"Next":    next,
	}))
}

// SearchSelectionCards is a POST although it only reads: the caller sends every
// already-selected participant ID, which overflows the server's header limit
// when put in a query string.
func (h *PlayerHandler) SearchSelectionCards(c *fiber.Ctx) error {
	query := c.FormValue("q")
	gender := c.FormValue("gender") // optional: "M" or "F"
	category := c.FormValue("eventCategory")
	if category == "women" {
		gender = "F"
	}
	selectAll := c.FormValue("selectAll") == "true" // if true, mark all returned players as checked

	players, err := h.searchPlayerSelectionUC.Execute(c.Context(), query, gender)
	if err != nil {
		return ErrorHandler(err)
	}

	// Build selected map: preserve existing selections OR select all returned
	selectedMap := make(map[string]bool)
	if selectAll {
		for _, p := range players {
			selectedMap[p.ID] = true
		}
	} else {
		for _, id := range c.Request().PostArgs().PeekMulti("participant_ids[]") {
			selectedMap[string(id)] = true
		}
	}

	lang := getLang(c)
	return c.Render("admin/partials/player-selection-cards", merge(tMap(lang), fiber.Map{
		"Players":     players,
		"SelectedIDs": selectedMap,
	}))
}

// ImportTemplate returns a downloadable player template.
// ?format=csv  → plain CSV
// (default)    → styled .xlsx with example data, column notes and Elo fields
func (h *PlayerHandler) ImportTemplate(c *fiber.Ctx) error {
	if c.Query("format") == "csv" {
		c.Set("Content-Type", "text/csv")
		c.Set("Content-Disposition", `attachment; filename="players_template.csv"`)
		return c.SendString(
			"first_name,second_name,last_name,second_last_name,national_id,birthdate,gender,country,department,singles_elo,doubles_elo,whatsapp_number,pin\n" +
				"John,Carlos,Doe,Gomez,001-150695-0000A,1995-06-15,M,MEX,IT,1200,1150,+5212345678,1234\n" +
				"Jane,,Smith,,002-220398-0000B,1998-03-22,F,USA,HR,1350,1300,+11234567890,4321\n",
		)
	}

	// ── Generate .xlsx inline ────────────────────────────────────────────────
	f := excelize.NewFile()
	defer f.Close()
	sheet := "Players"
	f.SetSheetName("Sheet1", sheet)

	// Header style: dark background, bold white text, centred
	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF", Size: 11},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"1a1a2e"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "bottom", Color: "4a4a8a", Style: 2},
		},
	})

	// Required field style: light yellow background
	requiredStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "1a1a2e", Size: 11},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"fff3cd"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})

	// Optional field style: light blue background
	optionalStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "1a1a2e", Size: 11},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"cfe2ff"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})

	// Example row style
	exampleStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Italic: true, Color: "555555"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"f8f9fa"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center"},
	})

	type col struct {
		Header   string
		Width    float64
		Optional bool
		Note     string
	}
	cols := []col{
		{"first_name", 16, false, ""},
		{"second_name", 16, true, "Second Name"},
		{"last_name", 16, false, ""},
		{"second_last_name", 16, true, "Second Last Name"},
		{"national_id", 20, true, "National ID / Cédula"},
		{"birthdate", 14, false, "YYYY-MM-DD"},
		{"gender", 10, false, "M or F"},
		{"country", 10, false, "3-letter code"},
		{"department", 16, true, "e.g. IT, HR, Sales"},
		{"singles_elo", 14, true, "Default: 500"},
		{"doubles_elo", 14, true, "Default: 500"},
		{"whatsapp_number", 18, true, "e.g. +50588888888"},
		{"pin", 10, true, "e.g. 1234"},
	}

	// Write header row (row 1)
	for i, c := range cols {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(sheet, cell, c.Header)
		if c.Optional {
			f.SetCellStyle(sheet, cell, cell, optionalStyle)
		} else {
			f.SetCellStyle(sheet, cell, cell, requiredStyle)
		}
	}

	// Notes row (row 2)
	noteStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Italic: true, Color: "888888", Size: 9},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"f1f1f1"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center"},
	})
	for i, c := range cols {
		if c.Note != "" {
			cell, _ := excelize.CoordinatesToCellName(i+1, 2)
			f.SetCellValue(sheet, cell, c.Note)
			f.SetCellStyle(sheet, cell, cell, noteStyle)
		}
	}

	// Header row (row 3) title
	headerRowCell, _ := excelize.CoordinatesToCellName(1, 3)
	headerRowEnd, _ := excelize.CoordinatesToCellName(len(cols), 3)
	f.SetCellValue(sheet, headerRowCell, "↓ Your data starts here")
	f.SetCellStyle(sheet, headerRowCell, headerRowEnd, headerStyle)

	// Example data rows (4 and 5)
	examples := [][]interface{}{
		{"John", "Carlos", "Doe", "Gomez", "001-150695-0000A", "1995-06-15", "M", "MEX", "IT", 1200, 1150, "+5212345678", "1234"},
		{"Jane", "", "Smith", "", "002-220398-0000B", "1998-03-22", "F", "USA", "HR", 1350, 1300, "+11234567890", "4321"},
	}
	for r, row := range examples {
		for c, val := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+4)
			f.SetCellValue(sheet, cell, val)
			f.SetCellStyle(sheet, cell, cell, exampleStyle)
		}
	}

	// Column widths
	for i, c := range cols {
		colLetter, _ := excelize.ColumnNumberToName(i + 1)
		f.SetColWidth(sheet, colLetter, colLetter, c.Width)
	}

	// Row heights
	f.SetRowHeight(sheet, 1, 22)
	f.SetRowHeight(sheet, 2, 16)
	f.SetRowHeight(sheet, 3, 18)

	// Freeze the header + note rows
	f.SetPanes(sheet, &excelize.Panes{
		Freeze:      true,
		Split:       false,
		XSplit:      0,
		YSplit:      3,
		TopLeftCell: "A4",
		ActivePane:  "bottomLeft",
	})

	// Legend: yellow = required, blue = optional
	legendSheet := "Legend"
	f.NewSheet(legendSheet)
	f.SetCellValue(legendSheet, "A1", "Column Guide")
	f.SetCellValue(legendSheet, "A3", "🟡 Yellow = Required")
	f.SetCellValue(legendSheet, "A4", "🔵 Blue = Optional (defaults to 500 if blank)")
	f.SetCellValue(legendSheet, "A6", "gender: M = Male, F = Female")
	f.SetCellValue(legendSheet, "A7", "country: use 3-letter ISO code (MEX, USA, CHN...)")
	f.SetCellValue(legendSheet, "A8", "department: player department (e.g. IT, HR, Sales, etc.)")
	f.SetCellValue(legendSheet, "A9", "birthdate: YYYY-MM-DD or DD/MM/YYYY")
	f.SetCellValue(legendSheet, "A10", "singles_elo / doubles_elo: FFTT starting points (default 500)")
	f.SetCellValue(legendSheet, "A11", "whatsapp_number: WhatsApp phone number (optional)")
	f.SetCellValue(legendSheet, "A12", "pin: 4-digit verification PIN (optional, default 1234)")
	f.SetColWidth(legendSheet, "A", "A", 55)

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "failed to generate template")
	}

	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set("Content-Disposition", `attachment; filename="players_template.xlsx"`)
	c.Set("Content-Length", strconv.Itoa(buf.Len()))
	return c.Send(buf.Bytes())
}

// Import handles multipart file upload of CSV/XLSX and bulk-inserts players.
func (h *PlayerHandler) Import(c *fiber.Ctx) error {
	file, err := c.FormFile("file")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(
			`<p class="text-red-400 font-bold">✗ No file uploaded</p>`,
		)
	}

	f, err := file.Open()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(
			`<p class="text-red-400 font-bold">✗ Failed to open file</p>`,
		)
	}
	defer f.Close()

	result, err := h.importPlayersUC.Execute(c.Context(), file.Filename, f)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(
			fmt.Sprintf(`<p class="text-red-400 font-bold">✗ %s</p>`, html.EscapeString(err.Error())),
		)
	}

	msg := fmt.Sprintf("Imported %d players", result.Imported)
	if result.Skipped > 0 {
		msg += fmt.Sprintf(", %d skipped", result.Skipped)
	}

	// Build error list HTML
	errHTML := ""
	if len(result.Errors) > 0 {
		errHTML = `<ul class="text-yellow-400 mt-2 space-y-1 text-xs">`
		for _, e := range result.Errors {
			errHTML += fmt.Sprintf(`<li>⚠ %s</li>`, html.EscapeString(e))
		}
		errHTML += `</ul>`
	}

	// Signal HTMX to refresh the player list after a short delay
	c.Set("HX-Trigger-After-Settle", `{"refreshPlayerList": true}`)

	return c.SendString(fmt.Sprintf(
		`<p class="text-green-400 font-bold mb-1">✓ %s</p>%s`,
		msg, errHTML,
	))
}
