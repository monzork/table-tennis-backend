package handler

import (
	"errors"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"table-tennis-backend/internal/interfaces/http/web"

	"table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/leaderboard"
	"table-tennis-backend/internal/application/tournament"
	divisionDomain "table-tennis-backend/internal/domain/division"
	eventdomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentdomain "table-tennis-backend/internal/domain/tournament"
	"table-tennis-backend/internal/interfaces/http/i18n"
)

type TournamentHandler struct {
	editEvents    *tournament.EditTournamentEventsUseCase
	createUC      *tournament.CreateTournamentUseCase
	updateUC      *tournament.UpdateTournamentUseCase
	getByID       *tournament.GetTournamentByIDUseCase
	getAll        *tournament.GetAllTournamentsUseCase
	deleteUC      *tournament.DeleteTournamentUseCase
	divisionUC    *division.DivisionUseCase
	leaderboardUC *leaderboard.GetLeaderboardUseCase
	exportPdfUC   *event.ExportEventPdfUseCase
	getBoardUC    *tournament.GetBoardDataUseCase
	autoEnrollUC  *event.AutoEnrollUseCase // set by WithAutoEnroll
}

func NewTournamentHandler(
	createUC *tournament.CreateTournamentUseCase,
	updateUC *tournament.UpdateTournamentUseCase,
	getByID *tournament.GetTournamentByIDUseCase,
	getAll *tournament.GetAllTournamentsUseCase,
	deleteUC *tournament.DeleteTournamentUseCase,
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

func (h *TournamentHandler) Create(c *web.Ctx) error {
	lang := getLang(c)
	e, err := h.createUC.Execute(c.Context(), createCommand(c))
	if err != nil {
		return ErrorHandler(err)
	}

	var rowBuf strings.Builder
	if err := c.App().Views().Render(&rowBuf, "admin/partials/tournament-row", web.Map{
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

func (h *TournamentHandler) Detail(c *web.Ctx) error {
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
	var enrollEvents []*eventdomain.Event
	var youthCategories, eventAges []string
	t, okT := res.tournament.(*tournamentdomain.Tournament)
	players, okP := res.players.([]*playerDomain.Player)
	if okT && okP {
		youthCategories, enrollEvents, candidates = event.EnrollOptions(t, players)
	}
	if okT {
		eventAges = t.AgeCategories()
	}

	return c.Render("admin/tournament-detail", merge(tMap(lang), web.Map{
		"Candidates":      candidates,
		"EnrollEvents":    enrollEvents,
		"YouthCategories": youthCategories,
		"EventAges":       eventAges,
		"Tournament":      res.tournament,
		"Divisions":       res.divisions,
	}), "layouts/admin")
}

func (h *TournamentHandler) Delete(c *web.Ctx) error {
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

func (h *TournamentHandler) DeleteBulk(c *web.Ctx) error {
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
		return c.SendStatus(web.StatusOK)
	}
	return c.Redirect("/admin/tournaments")
}

var eventDivisionSuffix = regexp.MustCompile(`\(([^)]+)\)\s*$`)

// EventDivisionName extracts the trailing "(Division Name)" suffix that
// CreateTournamentUseCase bakes into the event name, e.g. "... (1st Division)".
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
func sortEventsForPublicDisplay(events []*eventdomain.Event, divisions []*divisionDomain.Division) {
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

func (h *TournamentHandler) PublicDetail(c *web.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")

	type result struct {
		tournament *tournamentdomain.Tournament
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

	podiums := map[string]web.Map{}
	if res.tournament != nil {
		for _, e := range res.tournament.Events {
			if first, second, thirds := eventdomain.Podium(e); first != "" {
				podiums[e.ID] = web.Map{"First": first, "Second": second, "Thirds": thirds}
			}
		}
	}

	return c.Render("public/tournament-detail", merge(tMap(lang), web.Map{
		"Podiums":      podiums,
		"Tournament":   res.tournament,
		"Divisions":    res.divisions,
		"Type":         "Events", // highlight events tab in layout
		"OGImage":      c.BaseURL() + "/open_tdm.jpeg",
		"CanonicalURL": c.BaseURL() + c.Path(),
	}), "layouts/public")
}

func (h *TournamentHandler) PublicList(c *web.Ctx) error {
	lang := getLang(c)
	tournaments, err := h.getAll.Execute(c.Context())
	if err != nil {
		return ErrorHandler(err)
	}
	return c.Render("public/events", merge(tMap(lang), web.Map{
		"Tournaments":  tournaments,
		"Type":         "Events",
		"OGImage":      c.BaseURL() + "/open_tdm.jpeg",
		"Title":        "Tournaments",
		"CanonicalURL": c.BaseURL() + c.Path(),
	}), "layouts/public")
}

func (h *TournamentHandler) ExportEventPDF(c *web.Ctx) error {
	idStr := c.Params("id")
	pdfBytes, err := h.exportPdfUC.Execute(playerDomain.WithActor(c.Context(), adminUsername(c)), idStr, getLang(c))
	if err != nil {
		return ErrorHandler(err)
	}

	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"tournament_report_%s.pdf\"", idStr))
	return c.Send(pdfBytes)
}

type DivPriority struct {
	ID         string
	Name       string
	Priorities string
}

func buildDivPriorities(divs []*divisionDomain.Division, t *tournamentdomain.Tournament) []DivPriority {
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
func editFormData(lang string, t *tournamentdomain.Tournament, divs []*divisionDomain.Division) web.Map {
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
	type category struct{ Key, Label string }
	var missing []category
	for _, c := range tournament.MissingCategories(t) {
		kind := c.Key[len(c.Type):]
		missing = append(missing, category{c.Key, i18n.T(lang, "admin.tournaments."+c.Type) + " " + i18n.T(lang, "admin.tournaments."+strings.ToLower(kind))})
	}
	return merge(tMap(lang), web.Map{
		"Tournament":    t,
		"DivPriorities": buildDivPriorities(divs, t),
		"Divisions":     choices,
		"Selected":      selected,
		"Youth":         tournament.YouthAges(t),
		"YouthAges":     eventdomain.OrderedAgeCategories[1:],
		"Missing":       missing,
	})
}

func (h *TournamentHandler) ShowEditForm(c *web.Ctx) error {
	lang := getLang(c)
	id := c.Params("id")
	e, err := h.getByID.Execute(c.Context(), id)
	if err != nil {
		return ErrorHandler(err)
	}
	divs, _ := h.divisionUC.GetAll(c.Context())

	return c.Render("admin/partials/tournament-edit-form", editFormData(lang, e, divs))
}

func (h *TournamentHandler) Update(c *web.Ctx) error {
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
					return web.NewError(web.StatusBadRequest, err.Error())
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

		return c.Render("admin/partials/tournament-edit-form", merge(editFormData(lang, e, divs), web.Map{
			"Success": true,
		}))
	}
	return c.Redirect("/admin/tournaments/" + id)
}
