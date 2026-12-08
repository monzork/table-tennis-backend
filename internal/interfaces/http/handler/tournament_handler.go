package handler

import (
	"errors"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"table-tennis-backend/internal/domain/bracket"

	"github.com/gofiber/fiber/v2"
	"table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/leaderboard"
	"table-tennis-backend/internal/application/tournament"
	divisionDomain "table-tennis-backend/internal/domain/division"
	domainEvent "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	eventDomain "table-tennis-backend/internal/domain/tournament"
	"table-tennis-backend/internal/interfaces/http/i18n"
)

type TournamentHandler struct {
	editEvents    *tournament.EditTournamentEventsUseCase
	createUC      *tournament.CreateEventUseCase
	updateUC      *tournament.UpdateEventUseCase
	getByID       *tournament.GetEventByIDUseCase
	getAll        *tournament.GetAllEventsUseCase
	deleteUC      *tournament.DeleteEventUseCase
	divisionUC    *division.DivisionUseCase
	leaderboardUC *leaderboard.GetLeaderboardUseCase
	exportPdfUC   *event.ExportEventPdfUseCase
	getBoardUC    *tournament.GetBoardDataUseCase
	autoEnrollUC  *event.AutoEnrollUseCase // set by WithAutoEnroll
}

func (h *TournamentHandler) WithAutoEnroll(uc *event.AutoEnrollUseCase) *TournamentHandler {
	h.autoEnrollUC = uc
	return h
}

// AutoEnroll adds the picked players to the youth events matching their sex and
// age, one result line each. The page refreshes itself on "youth-enrolled".
// Route: POST /admin/tournaments/:id/auto-enroll
func (h *TournamentHandler) AutoEnroll(c *fiber.Ctx) error {
	if h.autoEnrollUC == nil {
		return c.SendStatus(fiber.StatusNotFound)
	}
	lang := getLang(c)
	var ids []string
	for _, raw := range c.Request().PostArgs().PeekMulti("playerId") {
		ids = append(ids, string(raw))
	}
	// Always 200: htmx doesn't swap in the body of an error response.
	if len(ids) == 0 {
		return c.Type("html").SendString(html.EscapeString(i18n.T(lang, "admin.auto_enroll.none")))
	}
	var results []event.AutoEnrollResult
	var err error
	if eventID := c.FormValue("eventId"); eventID != "" {
		results, err = h.autoEnrollUC.ExecuteInto(c.Context(), c.Params("id"), eventID, ids)
	} else {
		results, err = h.autoEnrollUC.Execute(c.Context(), c.Params("id"), ids)
	}
	if err != nil {
		slog.Error("auto enroll failed", "tournamentID", c.Params("id"), "err", err)
		return c.Type("html").SendString(html.EscapeString(i18n.T(lang, "admin.auto_enroll.failed")))
	}
	// Sign-ups go in a toast; whatever needs attention stays on the page.
	var added, problems []string
	for _, r := range results {
		var key string
		switch {
		case r.Err == nil:
			key = "admin.auto_enroll.done"
		case errors.Is(r.Err, event.ErrWomenOnly):
			key = "admin.auto_enroll.women_only"
		case errors.Is(r.Err, event.ErrAgeNotEligible):
			key = "admin.auto_enroll.too_old"
		case errors.Is(r.Err, event.ErrSuspectBirthdate):
			key = "admin.auto_enroll.bad_birthdate"
		case errors.Is(r.Err, event.ErrNoMatchingEvent):
			key = "admin.auto_enroll.no_event"
		case errors.Is(r.Err, event.ErrAlreadyEnrolled):
			key = "admin.auto_enroll.already"
		default:
			slog.Error("auto enroll failed", "tournamentID", c.Params("id"), "err", r.Err)
			key = "admin.auto_enroll.failed"
		}
		msg := i18n.T(lang, key)
		if r.Player != nil {
			msg = r.Player.FirstName + " " + r.Player.LastName + ": " + msg
		}
		if r.Err == nil || errors.Is(r.Err, event.ErrAlreadyEnrolled) {
			msg += " " + bracket.DisplayName(lang, r.Event.Name)
		}
		if r.NotDrawn {
			msg += " " + i18n.T(lang, "admin.auto_enroll.not_drawn")
		}
		if r.Err == nil {
			added = append(added, msg)
		}
		if r.Err != nil || r.NotDrawn {
			problems = append(problems, html.EscapeString(msg))
		}
	}
	if len(added) > 0 {
		text := strings.Join(added, "\n")
		if len(added) > 5 { // a longer list would run off the screen
			text = fmt.Sprintf("%d %s", len(added), i18n.T(lang, "admin.auto_enroll.count"))
		}
		c.Set("HX-Trigger", toastTrigger(text, "success", "youth-enrolled"))
	}
	return c.Type("html").SendString(strings.Join(problems, "<br>"))
}

func NewTournamentHandler(
	createUC *tournament.CreateEventUseCase,
	updateUC *tournament.UpdateEventUseCase,
	getByID *tournament.GetEventByIDUseCase,
	getAll *tournament.GetAllEventsUseCase,
	deleteUC *tournament.DeleteEventUseCase,
	divisionUC *division.DivisionUseCase,
	leaderboardUC *leaderboard.GetLeaderboardUseCase,
	exportPdfUC *event.ExportEventPdfUseCase,
	getBoardUC *tournament.GetBoardDataUseCase,
) *TournamentHandler {
	return &TournamentHandler{
		createUC:      createUC,
		updateUC:      updateUC,
		getByID:       getByID,
		getAll:        getAll,
		deleteUC:      deleteUC,
		divisionUC:    divisionUC,
		leaderboardUC: leaderboardUC,
		exportPdfUC:   exportPdfUC,
		getBoardUC:    getBoardUC,
	}
}

func (h *TournamentHandler) Create(c *fiber.Ctx) error {
	lang := getLang(c)
	name := c.FormValue("name")
	skipEloVal := c.FormValue("skipElo")
	skipElo := skipEloVal == "on" || skipEloVal == "true"
	var divisionIDs []string
	for _, rawId := range c.Request().PostArgs().PeekMulti("divisionIds[]") {
		divisionIDs = append(divisionIDs, string(rawId))
	}
	if len(divisionIDs) == 0 {
		if divID := c.FormValue("divisionId"); divID != "" {
			divisionIDs = append(divisionIDs, divID)
		}
	}
	if skipElo {
		divisionIDs = []string{"none"}
	}
	startDate := c.FormValue("startDate")
	endDate := c.FormValue("endDate")

	parseCategoryConfig := func(catKey string, defaultFormat string) tournament.CategoryConfig {
		auto := c.FormValue("auto"+catKey) == "on"
		format := c.FormValue("format" + catKey)
		if format == "" {
			format = c.FormValue("format")
			if format == "" {
				format = defaultFormat
			}
		}
		passCount := 2
		fmt.Sscanf(c.FormValue("groupPassCount"+catKey), "%d", &passCount)

		var ids []string
		for _, rawId := range c.Request().PostArgs().PeekMulti("participantIds" + catKey + "[]") {
			ids = append(ids, string(rawId))
		}

		// Fallback to global player pool if specific category pool is empty
		if len(ids) == 0 {
			for _, rawId := range c.Request().PostArgs().PeekMulti("participant_ids[]") {
				ids = append(ids, string(rawId))
			}
		}

		var ageCategories []string
		for _, rawAC := range c.Request().PostArgs().PeekMulti("ageCategories" + catKey + "[]") {
			ageCategories = append(ageCategories, string(rawAC))
		}

		return tournament.CategoryConfig{
			Auto:           auto,
			Format:         format,
			GroupPassCount: passCount,
			PlayerIDs:      ids,
			AgeCategories:  ageCategories,
		}
	}

	categories := map[tournament.Category]tournament.CategoryConfig{}
	for category, defaultFormat := range map[tournament.Category]string{
		tournament.SinglesMen:   "groups_elimination",
		tournament.SinglesWomen: "groups_elimination",
		tournament.DoublesMen:   "elimination",
		tournament.DoublesWomen: "elimination",
		tournament.DoublesMixed: "elimination",
		tournament.TeamsMen:     "round_robin",
		tournament.TeamsWomen:   "round_robin",
		tournament.TeamsMixed:   "round_robin",
		tournament.SinglesOpen:  "groups_elimination",
	} {
		categories[category] = parseCategoryConfig(string(category), defaultFormat)
	}

	// The youth boxes make boys' and girls' singles for each ticked bracket,
	// empty (players are added from the tournament page) and without an Open
	// event unless that singles card is also ticked.
	var youth []string
	for _, raw := range c.Request().PostArgs().PeekMulti("youthCategories[]") {
		youth = append(youth, string(raw))
	}
	if len(youth) > 0 {
		for _, category := range []tournament.Category{tournament.SinglesMen, tournament.SinglesWomen} {
			cfg := categories[category]
			if !cfg.Auto {
				cfg.Auto, cfg.YouthOnly, cfg.PlayerIDs, cfg.AgeCategories = true, true, nil, nil
			}
			cfg.AgeCategories = append(cfg.AgeCategories, youth...)
			categories[category] = cfg
		}
	}

	var customSinglesEvents []tournament.CustomEventConfig
	for i := 0; i < 20; i++ {
		suffix := strconv.Itoa(i)
		customName := c.FormValue("customEventName_" + suffix)
		if customName == "" {
			continue
		}
		var ids []string
		for _, rawId := range c.Request().PostArgs().PeekMulti("customEventParticipants_" + suffix + "[]") {
			ids = append(ids, string(rawId))
		}
		format := c.FormValue("customEventFormat_" + suffix)
		if format == "" {
			format = "groups_elimination"
		}
		passCount := 2
		fmt.Sscanf(c.FormValue("customEventPassCount_"+suffix), "%d", &passCount)
		parseElo := func(field string) int16 {
			v, err := strconv.ParseInt(strings.TrimSpace(c.FormValue(field+suffix)), 10, 16)
			if err != nil || v < 0 {
				return 0
			}
			return int16(v)
		}
		minElo, maxElo := parseElo("customEventMinElo_"), parseElo("customEventMaxElo_")
		// With a range, the event draws from the tournament's shared pool.
		if minElo > 0 || maxElo > 0 {
			ids = nil
			for _, rawId := range c.Request().PostArgs().PeekMulti("customEventPool[]") {
				ids = append(ids, string(rawId))
			}
		}
		customSinglesEvents = append(customSinglesEvents, tournament.CustomEventConfig{
			Range:          domainEvent.EloRange{Min: minElo, Max: maxElo, Gender: c.FormValue("customEventGender_" + suffix)},
			Name:           customName,
			Format:         format,
			GroupPassCount: passCount,
			PlayerIDs:      ids,
		})
	}

	var existingTournamentIDs []string
	for _, rawId := range c.Request().PostArgs().PeekMulti("existingTournamentIds[]") {
		existingTournamentIDs = append(existingTournamentIDs, string(rawId))
	}

	e, err := h.createUC.Execute(c.Context(), tournament.CreateTournamentCommand{
		Name:             name,
		DivisionIDs:      divisionIDs,
		SkipElo:          skipElo,
		StartDate:        startDate,
		EndDate:          endDate,
		Categories:       categories,
		CustomEvents:     customSinglesEvents,
		ExistingEventIDs: existingTournamentIDs,
	})
	if err != nil {
		return ErrorHandler(err)
	}

	var rowBuf strings.Builder
	if err := c.App().Config().Views.Render(&rowBuf, "admin/partials/tournament-row", fiber.Map{
		"Tournament": e,
		"T":          tMap(lang)["T"],
	}); err != nil {
		return ErrorHandler(err)
	}

	toastHTML := fmt.Sprintf(`
<td style="display:none;">
	<div id="toast-container" hx-swap-oob="beforeend">
		<div class="flex items-center gap-3 px-5 py-4 rounded-2xl bg-club-panel border border-white/10 shadow-2xl transition-all duration-500 max-w-sm toast-slide-in pointer-tournaments-auto">
			<svg class="w-5 h-5 text-emerald-400 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z"></path></svg>
			<span class="text-xs font-bold uppercase tracking-wider text-white/90">%s</span>
		</div>
	</div>
</td>`, html.EscapeString(fmt.Sprintf(msg(c, "msg.tournament_created"), e.Name)))

	rowStr := rowBuf.String()
	if idx := strings.LastIndex(rowStr, "</tr>"); idx != -1 {
		rowStr = rowStr[:idx] + toastHTML + rowStr[idx:]
	} else {
		rowStr = rowStr + toastHTML
	}

	c.Set("Content-Type", "text/html")
	return c.SendString(rowStr)
}

func (h *TournamentHandler) Detail(c *fiber.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")

	type result struct {
		tournament any
		err        error
		divisions  any
		players    any
	}
	var res result
	var wg sync.WaitGroup
	wg.Add(3)

	go func() {
		defer wg.Done()
		res.tournament, res.err = h.getByID.Execute(c.Context(), id)
	}()
	go func() {
		defer wg.Done()
		res.divisions, _ = h.divisionUC.GetAll(c.Context())
	}()
	go func() {
		defer wg.Done()
		res.players, _ = h.leaderboardUC.ExecuteSingles(c.Context())
	}()
	wg.Wait()

	if res.err != nil {
		return ErrorHandler(res.err)
	}

	var candidates []event.EnrollCandidate
	var enrollEvents []*domainEvent.Event
	var youthCategories, eventAges []string
	t, okT := res.tournament.(*eventDomain.Tournament)
	players, okP := res.players.([]*playerDomain.Player)
	if okT && okP {
		youthCategories, enrollEvents, candidates = event.EnrollOptions(t, players)
	}
	if okT {
		for _, age := range domainEvent.OrderedAgeCategories {
			if slices.ContainsFunc(t.Events, func(e *domainEvent.Event) bool { return e.AgeCategory == age }) {
				eventAges = append(eventAges, age)
			}
		}
	}

	return c.Render("admin/tournament-detail", merge(tMap(lang), fiber.Map{
		"Candidates":      candidates,
		"EnrollEvents":    enrollEvents,
		"YouthCategories": youthCategories,
		"EventAges":       eventAges,
		"Tournament":      res.tournament,
		"Divisions":       res.divisions,
		"Players":         res.players,
	}), "layouts/admin")
}

func (h *TournamentHandler) Delete(c *fiber.Ctx) error {
	id := c.Params("id")
	if err := h.deleteUC.Execute(c.Context(), id); err != nil {
		return ErrorHandler(err)
	}

	if c.Get("HX-Request") != "" {
		if c.Get("HX-Current-URL") != "" && fmt.Sprintf("/admin/tournaments/%s", id) == c.Get("HX-Current-URL") {
			c.Set("HX-Redirect", "/admin/tournaments")
		}
		return c.SendString("")
	}
	return c.SendString("")
}

func (h *TournamentHandler) DeleteBulk(c *fiber.Ctx) error {
	var body struct {
		IDs []string `json:"ids" form:"ids"`
	}
	if err := c.BodyParser(&body); err != nil {
		return ErrorHandler(err)
	}

	if len(body.IDs) > 0 {
		if err := h.deleteUC.ExecuteBulk(c.Context(), body.IDs); err != nil {
			return ErrorHandler(err)
		}
	}

	if c.Get("HX-Request") != "" {
		c.Set("HX-Redirect", "/admin/tournaments")
		return c.SendStatus(fiber.StatusOK)
	}
	return c.Redirect("/admin/tournaments")
}

var eventDivisionSuffix = regexp.MustCompile(`\(([^)]+)\)\s*$`)

// EventDivisionName extracts the trailing "(Division Name)" suffix that
// CreateEventUseCase bakes into the event name, e.g. "... (1st Division)".
func EventDivisionName(name string) string {
	m := eventDivisionSuffix.FindStringSubmatch(name)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func genderRank(category string) int {
	switch category {
	case "women":
		return 0
	case "men":
		return 1
	default:
		return 2
	}
}

// sortEventsForPublicDisplay orders category cards female-first (lowest
// division first), then male (lowest division first), then mixed/open.
func sortEventsForPublicDisplay(events []*domainEvent.Event, divisions []*divisionDomain.Division) {
	order := make(map[string]int, len(divisions))
	for _, d := range divisions {
		order[d.Name] = d.DisplayOrder
	}
	sort.SliceStable(events, func(i, j int) bool {
		gi, gj := genderRank(events[i].EventCategory), genderRank(events[j].EventCategory)
		if gi != gj {
			return gi < gj
		}
		oi, oj := order[EventDivisionName(events[i].Name)], order[EventDivisionName(events[j].Name)]
		return oi < oj
	})
}

func (h *TournamentHandler) PublicDetail(c *fiber.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")

	type result struct {
		tournament *eventDomain.Tournament
		err        error
		divisions  []*divisionDomain.Division
	}
	var res result
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		res.tournament, res.err = h.getByID.Execute(c.Context(), id)
	}()
	go func() {
		defer wg.Done()
		res.divisions, _ = h.divisionUC.GetAll(c.Context())
	}()
	wg.Wait()

	if res.err != nil {
		return ErrorHandler(res.err)
	}

	if res.tournament != nil {
		sortEventsForPublicDisplay(res.tournament.Events, res.divisions)
	}

	return c.Render("public/tournament-detail", merge(tMap(lang), fiber.Map{
		"Tournament":   res.tournament,
		"Divisions":    res.divisions,
		"Type":         "Events", // highlight events tab in layout
		"OGImage":      c.BaseURL() + "/open_tdm.jpeg",
		"CanonicalURL": c.BaseURL() + c.Path(),
	}), "layouts/public")
}

func (h *TournamentHandler) PublicList(c *fiber.Ctx) error {
	lang := getLang(c)
	tournaments, err := h.getAll.Execute(c.Context())
	if err != nil {
		return ErrorHandler(err)
	}
	return c.Render("public/events", merge(tMap(lang), fiber.Map{
		"Tournaments":  tournaments,
		"Type":         "Events",
		"OGImage":      c.BaseURL() + "/open_tdm.jpeg",
		"Title":        "Tournaments",
		"CanonicalURL": c.BaseURL() + c.Path(),
	}), "layouts/public")
}

func (h *TournamentHandler) ExportEventPDF(c *fiber.Ctx) error {
	idStr := c.Params("id")
	pdfBytes, err := h.exportPdfUC.Execute(playerDomain.WithActor(c.Context(), adminUsername(c)), idStr, getLang(c))
	if err != nil {
		return ErrorHandler(err)
	}

	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"tournament_report_%s.pdf\"", idStr))
	return c.Send(pdfBytes)
}

func (h *TournamentHandler) getBoardData(c *fiber.Ctx, eventID string) (*eventDomain.Tournament, []*divisionDomain.Division, []event.BoardCard, []event.BoardCard, []event.BoardCard, error) {
	return h.getBoardUC.Execute(c.Context(), eventID)
}

func (h *TournamentHandler) AdminBoard(c *fiber.Ctx) error {
	lang := getLang(c)
	e, _, scheduled, inProgress, finished, err := h.getBoardData(c, c.Params("id"))
	if err != nil {
		return ErrorHandler(err)
	}

	// Build AllDivisions and AllCategories from the board cards
	uniqueDivsMap := make(map[string]bool)
	uniqueCatsMap := make(map[string]bool)
	for _, card := range scheduled {
		if card.DivisionName != "" {
			uniqueDivsMap[card.DivisionName] = true
		}
		if card.Category != "" {
			uniqueCatsMap[card.Category] = true
		}
	}
	for _, card := range inProgress {
		if card.DivisionName != "" {
			uniqueDivsMap[card.DivisionName] = true
		}
		if card.Category != "" {
			uniqueCatsMap[card.Category] = true
		}
	}
	for _, card := range finished {
		if card.DivisionName != "" {
			uniqueDivsMap[card.DivisionName] = true
		}
		if card.Category != "" {
			uniqueCatsMap[card.Category] = true
		}
	}
	var allDivs []string
	for d := range uniqueDivsMap {
		allDivs = append(allDivs, d)
	}
	var allCats []string
	for cat := range uniqueCatsMap {
		allCats = append(allCats, cat)
	}

	// Parse filter params
	q := strings.ToLower(c.Query("q"))
	var selectedDivs []string
	for _, d := range c.Request().URI().QueryArgs().PeekMulti("div") {
		selectedDivs = append(selectedDivs, string(d))
	}
	var selectedCats []string
	for _, cat := range c.Request().URI().QueryArgs().PeekMulti("cat") {
		selectedCats = append(selectedCats, string(cat))
	}

	if c.Query("q") != "" || len(selectedDivs) > 0 || len(selectedCats) > 0 {
		scheduled = FilterEventBoardCards(scheduled, q, selectedDivs, selectedCats)
		inProgress = FilterEventBoardCards(inProgress, q, selectedDivs, selectedCats)
		finished = FilterEventBoardCards(finished, q, selectedDivs, selectedCats)
	}
	selectedDivsMap := make(map[string]bool)
	for _, d := range selectedDivs {
		selectedDivsMap[d] = true
	}
	selectedCatsMap := make(map[string]bool)
	for _, cat := range selectedCats {
		selectedCatsMap[cat] = true
	}

	// Build tables from tournament NumTables
	tables := buildEventTables(e, inProgress)

	return c.Render("admin/tournament-board", merge(tMap(lang), fiber.Map{
		"Tournament":    e,
		"Scheduled":     scheduled,
		"InProgress":    inProgress,
		"Finished":      finished,
		"AllDivisions":  allDivs,
		"AllCategories": allCats,
		"QueryQ":        c.Query("q"),
		"SelectedDivs":  selectedDivsMap,
		"SelectedCats":  selectedCatsMap,
		"Tables":        tables,
	}), "layouts/admin")
}

func (h *TournamentHandler) PublicTVDashboard(c *fiber.Ctx) error {
	lang := getLang(c)
	e, _, scheduled, inProgress, finished, err := h.getBoardData(c, c.Params("id"))
	if err != nil {
		return ErrorHandler(err)
	}

	tables := buildEventTables(e, inProgress)

	return c.Render("public/tournament-board", merge(tMap(lang), fiber.Map{
		"Tournament": e,
		"Scheduled":  scheduled,
		"InProgress": inProgress,
		"Finished":   finished,
		"Tables":     tables,
	}))
}

func (h *TournamentHandler) BoardColumns(c *fiber.Ctx) error {
	lang := getLang(c)
	e, _, scheduled, inProgress, finished, err := h.getBoardData(c, c.Params("id"))
	if err != nil {
		return c.SendString("<div class='text-red-400'>" + msg(c, "msg.board_error") + "</div>")
	}

	q := strings.ToLower(c.Query("q"))
	var selectedDivs []string
	for _, d := range c.Request().URI().QueryArgs().PeekMulti("div") {
		selectedDivs = append(selectedDivs, string(d))
	}
	var selectedCats []string
	for _, cat := range c.Request().URI().QueryArgs().PeekMulti("cat") {
		selectedCats = append(selectedCats, string(cat))
	}

	if c.Query("q") != "" || len(selectedDivs) > 0 || len(selectedCats) > 0 {
		scheduled = FilterEventBoardCards(scheduled, q, selectedDivs, selectedCats)
		inProgress = FilterEventBoardCards(inProgress, q, selectedDivs, selectedCats)
		finished = FilterEventBoardCards(finished, q, selectedDivs, selectedCats)
	}

	tables := buildEventTables(e, inProgress)
	return c.Render("admin/partials/tournament-board-columns", merge(tMap(lang), fiber.Map{
		"Tournament": e,
		"Scheduled":  scheduled,
		"InProgress": inProgress,
		"Finished":   finished,
		"Tables":     tables,
	}))
}

func (h *TournamentHandler) TournamentHealth(c *fiber.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")
	t, err := h.getByID.Execute(c.Context(), id)
	if err != nil {
		return ErrorHandler(err)
	}

	return c.Render("admin/tournament-health", merge(tMap(lang), fiber.Map{
		"Tournament": t,
	}), "layouts/admin")
}

func (h *TournamentHandler) TournamentHealthMetrics(c *fiber.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")
	t, err := h.getByID.Execute(c.Context(), id)
	if err != nil {
		return ErrorHandler(err)
	}

	// Calculate overall metrics by summing up event metrics if available
	// Alternatively, if the metrics are aggregated on the frontend or backend,
	// we will calculate them from the underlying events.
	var overall domainEvent.TournamentMetrics
	var combinedDuration int
	var matchesCount int

	for _, e := range t.Events {
		if e.Metrics != nil {
			overall.TotalMatchesPlayed += e.Metrics.TotalMatchesPlayed
			overall.TotalSetsPlayed += e.Metrics.TotalSetsPlayed
			overall.TotalPointsScored += e.Metrics.TotalPointsScored
			overall.CleanSweeps += e.Metrics.CleanSweeps
			overall.DecidingSets += e.Metrics.DecidingSets
			overall.Walkovers += e.Metrics.Walkovers

			if e.Metrics.LongestMatchDurationSeconds > overall.LongestMatchDurationSeconds {
				overall.LongestMatchDurationSeconds = e.Metrics.LongestMatchDurationSeconds
				overall.LongestMatchID = e.Metrics.LongestMatchID
			}

			combinedDuration += e.Metrics.AverageMatchDurationSeconds * e.Metrics.TotalMatchesPlayed
			matchesCount += e.Metrics.TotalMatchesPlayed
		}
	}

	if matchesCount > 0 {
		overall.AverageMatchDurationSeconds = combinedDuration / matchesCount
		overall.AveragePointsPerMatch = float64(overall.TotalPointsScored) / float64(matchesCount)
		overall.AverageSetsPerMatch = float64(overall.TotalSetsPlayed) / float64(matchesCount)
	}

	// Set pointer to struct or nil if no matches
	var metricsPtr *domainEvent.TournamentMetrics
	if matchesCount > 0 {
		metricsPtr = &overall
	}

	avgMatchMinutes := 0
	if metricsPtr != nil {
		avgMatchMinutes = overall.AverageMatchDurationSeconds / 60
	}

	return c.Render("admin/partials/tournament-health-metrics", merge(tMap(lang), fiber.Map{
		"Metrics":         metricsPtr,
		"AvgMatchMinutes": avgMatchMinutes,
	}))
}

// buildEventTables creates a TableVM slice from an tournament's NumTables + occupied tables.
func buildEventTables(e *eventDomain.Tournament, inProgress []event.BoardCard) []TableVM {
	var tables []TableVM
	if e == nil {
		return tables
	}

	numTables := e.NumTables
	for _, t := range e.Events {
		if t.NumTables > numTables {
			numTables = t.NumTables
		}
	}

	if numTables <= 0 {
		return tables
	}

	usedTables := make(map[int]bool)
	for _, match := range inProgress {
		if match.TableNumber != nil {
			usedTables[*match.TableNumber] = true
		}
	}

	for i := 1; i <= numTables; i++ {
		tables = append(tables, TableVM{
			Number: i,
			IsUsed: usedTables[i],
		})
	}
	return tables
}

type DivPriority struct {
	ID         string
	Name       string
	Priorities string
}

func buildDivPriorities(divs []*divisionDomain.Division, t *eventDomain.Tournament) []DivPriority {
	var divPriorities []DivPriority
	for _, d := range divs {
		var pStr string
		if p := t.TablePriorityFor(d.ID); len(p) > 0 {
			var pStrs []string
			for _, num := range p {
				pStrs = append(pStrs, strconv.Itoa(num))
			}
			pStr = strings.Join(pStrs, ",")
		}
		divPriorities = append(divPriorities, DivPriority{
			ID:         d.ID,
			Name:       d.Name,
			Priorities: pStr,
		})
	}
	return divPriorities
}

// WithEditEvents lets the edit form change ranking and events too.
func (h *TournamentHandler) WithEditEvents(uc *tournament.EditTournamentEventsUseCase) *TournamentHandler {
	h.editEvents = uc
	return h
}

// editFormData is what the edit form shows about ranking and events.
func editFormData(lang string, t *eventDomain.Tournament, divs []*divisionDomain.Division) fiber.Map {
	selected := map[string]bool{}
	for _, id := range t.DivisionIDs {
		selected[id] = true
	}
	// Retired divisions stay listed while the tournament still uses them.
	gendered := map[string]bool{}
	for _, d := range divisionDomain.OnlyGendered(divs) {
		gendered[d.ID] = true
	}
	var choices []*divisionDomain.Division
	for _, d := range divs {
		if gendered[d.ID] || selected[d.ID] {
			choices = append(choices, d)
		}
	}
	existing := map[string]bool{}
	for _, e := range t.Events {
		if e.AgeCategory == "" || e.AgeCategory == "open" {
			existing[e.Type+":"+e.EventCategory] = true
		}
	}
	type category struct{ Key, Label string }
	var missing []category
	for _, c := range tournament.EventCategories {
		if !existing[c.Type+":"+c.Category] {
			kind := c.Key[len(c.Type):]
			missing = append(missing, category{c.Key, i18n.T(lang, "admin.tournaments."+c.Type) + " " + i18n.T(lang, "admin.tournaments."+strings.ToLower(kind))})
		}
	}
	return merge(tMap(lang), fiber.Map{
		"Tournament":    t,
		"DivPriorities": buildDivPriorities(divs, t),
		"Divisions":     choices,
		"Selected":      selected,
		"Youth":         tournament.YouthAges(t),
		"YouthAges":     domainEvent.OrderedAgeCategories[1:],
		"Missing":       missing,
	})
}

func (h *TournamentHandler) ShowEditForm(c *fiber.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")
	e, err := h.getByID.Execute(c.Context(), id)
	if err != nil {
		return ErrorHandler(err)
	}
	divs, _ := h.divisionUC.GetAll(c.Context())

	return c.Render("admin/partials/tournament-edit-form", editFormData(lang, e, divs))
}

func (h *TournamentHandler) Update(c *fiber.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")
	name := c.FormValue("name")
	startDate := c.FormValue("startDate")
	endDate := c.FormValue("endDate")
	var numTables int
	fmt.Sscanf(c.FormValue("numTables"), "%d", &numTables)
	federationEndorsedVal := c.FormValue("federationEndorsed")
	federationEndorsed := federationEndorsedVal == "on" || federationEndorsedVal == "true"
	includeIDPhotosVal := c.FormValue("includeIDPhotosInReport")
	includeIDPhotosInReport := includeIDPhotosVal == "on" || includeIDPhotosVal == "true"

	tablePriorities := make(map[string][]int)
	for key, value := range c.Request().PostArgs().All() {
		k := string(key)
		if strings.HasPrefix(k, "priority_") {
			divID := strings.TrimPrefix(k, "priority_")
			valStr := string(value)
			var tables []int
			for _, part := range strings.Split(valStr, ",") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				if t, err := strconv.Atoi(part); err == nil {
					tables = append(tables, t)
				}
			}
			if len(tables) > 0 {
				tablePriorities[divID] = tables
			}
		}
	}

	// The marker keeps callers that send only the basic fields from having
	// their ranking and events read as unticked.
	editsEvents := h.editEvents != nil && c.FormValue("editEvents") != ""
	if editsEvents {
		many := func(key string) (out []string) {
			for _, v := range c.Request().PostArgs().PeekMulti(key) {
				out = append(out, string(v))
			}
			return out
		}
		cmd := tournament.EditEventsCommand{
			TournamentID: id, Name: name, StartDate: startDate, EndDate: endDate, NumTables: numTables,
			SkipElo: c.FormValue("skipElo") != "", Youth: many("youthCategories[]"), Add: many("addCategories[]"),
		}
		for _, d := range many("divisionIds[]") {
			if d != "none" {
				cmd.DivisionIDs = append(cmd.DivisionIDs, d)
			}
		}
		for _, eventID := range many("eventIds[]") {
			passCount, _ := strconv.Atoi(c.FormValue("passCount_" + eventID))
			cmd.Changes = append(cmd.Changes, tournament.EventChange{
				ID: eventID, Format: c.FormValue("format_" + eventID), GroupPassCount: passCount,
				Remove: c.FormValue("remove_"+eventID) != "",
			})
		}
		if err := h.editEvents.Execute(c.Context(), cmd); err != nil {
			for _, known := range []error{tournament.ErrEventNotEmpty, tournament.ErrEventHasPlay, tournament.ErrRankingHasPlay, tournament.ErrInvalidDivision} {
				if errors.Is(err, known) {
					return fiber.NewError(fiber.StatusBadRequest, err.Error())
				}
			}
			return ErrorHandler(err)
		}
	}

	e, err := h.updateUC.Execute(c.Context(), id, name, startDate, endDate, numTables, tablePriorities, federationEndorsed, includeIDPhotosInReport)
	if err != nil {
		return ErrorHandler(err)
	}

	if c.Get("HX-Request") != "" {
		c.Set("HX-Trigger", "tournament-updated")
		divs, _ := h.divisionUC.GetAll(c.Context())
		if editsEvents {
			c.Set("HX-Refresh", "true")
		}

		return c.Render("admin/partials/tournament-edit-form", merge(editFormData(lang, e, divs), fiber.Map{
			"Success": true,
		}))
	}
	return c.Redirect("/admin/tournaments/" + id)
}

func FilterEventBoardCards(cards []event.BoardCard, q string, divs []string, cats []string) []event.BoardCard {
	if q == "" && len(divs) == 0 && len(cats) == 0 {
		return cards
	}

	divMap := make(map[string]bool)
	for _, d := range divs {
		divMap[d] = true
	}

	catMap := make(map[string]bool)
	for _, cat := range cats {
		catMap[cat] = true
	}

	var filtered []event.BoardCard
	for _, card := range cards {
		matchesSearch := q == "" || strings.Contains(strings.ToLower(card.PlayerAName), q) ||
			strings.Contains(strings.ToLower(card.PlayerBName), q) ||
			strings.Contains(strings.ToLower(card.GroupName), q)
		matchesDiv := len(divMap) == 0 || divMap[card.DivisionName]
		matchesCat := len(catMap) == 0 || catMap[card.Category]

		if matchesSearch && matchesDiv && matchesCat {
			filtered = append(filtered, card)
		}
	}
	return filtered
}
