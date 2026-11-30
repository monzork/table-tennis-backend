package tournament

import (
	"context"
	"fmt"
	"sort"
	"strings"
	divisionDomain "table-tennis-backend/internal/domain/division"
	eventDomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentDomain "table-tennis-backend/internal/domain/tournament"
	"time"
)

type CategoryConfig struct {
	Auto           bool
	Format         string
	GroupPassCount int
	PlayerIDs      []string
	// AgeCategories lists which age tiers this category should generate
	// child events for -- "open" (the default, adult/no age limit) plus
	// any of "u11"/"u13"/"u15"/"u19". A nil/empty slice is normalized to
	// ["open"] by processCategory, so every existing caller keeps today's
	// exact behavior unless it opts into age tiers explicitly. "open" is
	// always included even if the caller only lists youth tiers, since
	// dropping the adult event entirely is never implied by picking one or
	// more youth brackets.
	AgeCategories []string
}

// normalizedAgeCategories returns cfg.AgeCategories with "open" guaranteed
// present (defaulting to just ["open"] when empty), deduplicated, in a
// stable order (event.OrderedAgeCategories) so generated child events are
// always created youngest-to-oldest.
func normalizedAgeCategories(cfg CategoryConfig) []string {
	requested := make(map[string]bool, len(cfg.AgeCategories)+1)
	requested["open"] = true
	for _, ac := range cfg.AgeCategories {
		if ac != "" {
			requested[ac] = true
		}
	}
	var out []string
	for _, ac := range eventDomain.OrderedAgeCategories {
		if requested[ac] {
			out = append(out, ac)
		}
	}
	return out
}

// ageCategoryLabel returns the human-readable suffix for a non-"open" age
// category, e.g. "u13" -> "U13". "open" callers should skip suffixing
// entirely rather than call this, to keep today's event names unchanged.
func ageCategoryLabel(ageCategory string) string {
	return strings.ToUpper(ageCategory)
}

// CustomEventConfig defines one manually-named child event with a hand-picked
// player roster, bypassing gender/division auto-grouping entirely.
type CustomEventConfig struct {
	Name           string
	Format         string
	GroupPassCount int
	PlayerIDs      []string
	// MinElo/MaxElo (inclusive, 0 = no limit) turn PlayerIDs into a pool: the
	// event takes only those rated inside the range. Gender ("M"/"F", ""
	// = both) narrows it further.
	MinElo, MaxElo int16
	Gender         string
}

func (c CustomEventConfig) byElo() bool { return c.MinElo > 0 || c.MaxElo > 0 }

func (c CustomEventConfig) accepts(p *playerDomain.Player) bool {
	if !c.byElo() {
		return true
	}
	return (c.Gender == "" || p.Gender == c.Gender) &&
		p.SinglesElo >= c.MinElo && (c.MaxElo == 0 || p.SinglesElo <= c.MaxElo)
}

type CreateEventUseCase struct {
	tournamentRepo tournamentDomain.Repository
	eventRepo      eventDomain.Repository
	playerRepo     playerDomain.Repository
	divisionRepo   divisionDomain.Repository
}

func NewCreateEventUseCase(
	tournamentRepo tournamentDomain.Repository,
	eventRepo eventDomain.Repository,
	playerRepo playerDomain.Repository,
	divisionRepo divisionDomain.Repository,
) *CreateEventUseCase {
	return &CreateEventUseCase{
		tournamentRepo: tournamentRepo,
		eventRepo:      eventRepo,
		playerRepo:     playerRepo,
		divisionRepo:   divisionRepo,
	}
}

func (uc *CreateEventUseCase) Execute(
	ctx context.Context,
	name string,
	divisionIDs []string,
	skipElo bool,
	startDateStr, endDateStr string,
	singlesMen, singlesWomen, doublesMen, doublesWomen, doublesMixed, teamsMen, teamsWomen, teamsMixed, singlesOpen CategoryConfig,
	customSinglesEvents []CustomEventConfig,
	existingTournamentIDs []string,
) (*tournamentDomain.Tournament, error) {
	start, err := time.Parse("2006-01-02", startDateStr)
	if err != nil {
		return nil, err
	}
	end, err := time.Parse("2006-01-02", endDateStr)
	if err != nil {
		return nil, err
	}

	e, err := tournamentDomain.NewTournament(idgen.Generate(), name, divisionIDs, skipElo, start, end)
	if err != nil {
		return nil, err
	}

	var divs []*divisionDomain.Division
	if !skipElo && len(divisionIDs) > 0 {
		for _, did := range divisionIDs {
			if did != "" && did != "none" {
				div, err := uc.divisionRepo.GetById(ctx, did)
				if err != nil {
					return nil, fmt.Errorf("failed to fetch division: %w", err)
				}
				divs = append(divs, div)
			}
		}
	}

	// Collect all unique player IDs across all categories and batch-load them
	allIDSet := make(map[string]bool)
	for _, cfg := range []CategoryConfig{singlesMen, singlesWomen, doublesMen, doublesWomen, doublesMixed, teamsMen, teamsWomen, teamsMixed, singlesOpen} {
		if !cfg.Auto {
			continue
		}
		for _, idStr := range cfg.PlayerIDs {
			if idStr != "" {
				allIDSet[idStr] = true
			}
		}
	}
	for _, cfg := range customSinglesEvents {
		for _, idStr := range cfg.PlayerIDs {
			if idStr != "" {
				allIDSet[idStr] = true
			}
		}
	}
	allIDs := make([]string, 0, len(allIDSet))
	for id := range allIDSet {
		allIDs = append(allIDs, id)
	}
	playerCache := make(map[string]*playerDomain.Player)
	if len(allIDs) > 0 {
		loaded, err := uc.playerRepo.GetByIDs(ctx, allIDs)
		if err == nil {
			for _, p := range loaded {
				playerCache[p.ID] = p
			}
		}
	}

	// Helper to create a event under this tournament
	createSubTourney := func(tName string, tType string, tFormat string, category string, ageCategory string, groupPassCount int, players []*playerDomain.Player, skipDivisionSplit bool, useGenderDivisions bool) error {
		t, err := eventDomain.NewEvent(idgen.Generate(), tName, tType, tFormat, category, ageCategory, start, end, []eventDomain.Rule{}, groupPassCount, players, false)
		if err != nil {
			return err
		}
		t.TournamentID = &e.ID
		t.SkipElo = skipElo
		t.NumTables = e.NumTables
		t.SkipDivisionSplit = skipDivisionSplit
		t.UseGenderDivisions = useGenderDivisions
		e.Events = append(e.Events, t)
		return nil
	}

	// Helper to get qualified players for a category (from cache)
	getPlayers := func(ids []string, gender string, isDoubles bool, ageCategory string) []*playerDomain.Player {
		var players []*playerDomain.Player
		for _, idStr := range ids {
			p, ok := playerCache[idStr]
			if !ok {
				continue
			}
			if gender != "" && p.Gender != gender {
				continue
			}
			if ageCategory != "" && ageCategory != "open" && !eventDomain.IsAgeEligible(p, ageCategory, start.Year()) {
				continue
			}
			if !skipElo && len(divs) > 0 {
				eloVal := p.DivisionEloFor(ageCategory, "singles")
				if isDoubles {
					eloVal = p.DoublesElo
				}
				matched := false
				for _, div := range divs {
					if div.ContainsElo(int16(eloVal)) {
						matched = true
						break
					}
				}
				if !matched {
					continue
				}
			}
			players = append(players, p)
		}
		return players
	}

	processCategory := func(cfg CategoryConfig, suffix, tType, categoryGender string, isDoubles bool) {
		if !cfg.Auto {
			return
		}

		catArg := categoryGender
		if categoryGender == "M" {
			catArg = "men"
		} else if categoryGender == "F" {
			catArg = "women"
		} else {
			catArg = "open"
		}

		for _, ageCategory := range normalizedAgeCategories(cfg) {
			ageSuffix := suffix
			if ageCategory != "open" {
				ageSuffix = fmt.Sprintf("%s (%s)", suffix, ageCategoryLabel(ageCategory))
			}

			allCatPlayers := getPlayers(cfg.PlayerIDs, categoryGender, isDoubles, ageCategory)

			if skipElo || len(divs) == 0 || len(allCatPlayers) == 0 {
				// A category with no players selected yet still gets its event
				// created (empty) rather than being skipped entirely -- an admin
				// needs an existing event to add players to later via the event
				// edit form; there was previously nothing to add players to.
				tName := fmt.Sprintf("%s - %s", e.Name, ageSuffix)
				// If this category has no players yet but the tournament has
				// gender-specific divisions selected for its gender, mark it so
				// that once players are added, the bracket view auto-classifies
				// them into those bands (see bracket.BuildBracket) instead of
				// silently falling back to the gender-agnostic ones.
				useGenderDivisions := false
				if len(allCatPlayers) == 0 {
					for _, div := range divs {
						if div.Gender != "" && !strings.EqualFold(div.Gender, "both") && div.MatchesGender(categoryGender) {
							useGenderDivisions = true
							break
						}
					}
				}
				_ = createSubTourney(tName, tType, cfg.Format, catArg, ageCategory, cfg.GroupPassCount, allCatPlayers, len(divs) == 0, useGenderDivisions)
			} else {
				// Group by division
				for _, div := range divs {
					// A division only applies to categories of its own gender --
					// Gender=="both" divisions apply to every category, but a
					// gender-specific division (e.g. a new "1st Division (Men)"
					// band) must not also pull players into a differently-
					// gendered category just because their Elo happens to fall
					// in that band's numeric range too.
					if !div.MatchesGender(categoryGender) {
						continue
					}

					var divPlayers []*playerDomain.Player
					for _, p := range allCatPlayers {
						eloVal := p.DivisionEloFor(ageCategory, "singles")
						if isDoubles {
							eloVal = p.DoublesElo
						}
						if div.ContainsElo(int16(eloVal)) {
							divPlayers = append(divPlayers, p)
						}
					}

					if len(divPlayers) > 0 {
						tName := fmt.Sprintf("%s - %s (%s)", e.Name, ageSuffix, div.Name)
						useGenderDivisions := div.Gender != "" && !strings.EqualFold(div.Gender, "both")
						_ = createSubTourney(tName, tType, cfg.Format, catArg, ageCategory, cfg.GroupPassCount, divPlayers, false, useGenderDivisions)
					}
				}
			}
		}
	}

	processCategory(singlesMen, "Men's Singles", "singles", "M", false)
	processCategory(singlesWomen, "Women's Singles", "singles", "F", false)
	processCategory(doublesMen, "Men's Doubles", "doubles", "M", true)
	processCategory(doublesWomen, "Women's Doubles", "doubles", "F", true)
	processCategory(doublesMixed, "Mixed Doubles", "doubles", "", true)
	processCategory(teamsMen, "Men's Teams", "teams", "M", false)
	processCategory(teamsWomen, "Women's Teams", "teams", "F", false)
	processCategory(teamsMixed, "Mixed Teams", "teams", "", false)
	processCategory(singlesOpen, "Open Singles", "singles", "", false)

	// A selected player no Elo range takes would silently miss the tournament,
	// so that is an error rather than a skip.
	pooled, placed := make(map[string]bool), make(map[string]bool)
	for _, cfg := range customSinglesEvents {
		if cfg.Name == "" || !cfg.byElo() {
			continue
		}
		if cfg.MaxElo > 0 && cfg.MinElo > cfg.MaxElo {
			return nil, fmt.Errorf("%s: minimum Elo %d is above maximum %d", cfg.Name, cfg.MinElo, cfg.MaxElo)
		}
		for _, idStr := range cfg.PlayerIDs {
			if p, ok := playerCache[idStr]; ok {
				pooled[idStr] = true
				if cfg.accepts(p) {
					placed[idStr] = true
				}
			}
		}
	}
	var unplaced []string
	for idStr := range pooled {
		if p := playerCache[idStr]; !placed[idStr] {
			unplaced = append(unplaced, fmt.Sprintf("%s %s (%d)", p.FirstName, p.LastName, p.SinglesElo))
		}
	}
	if len(unplaced) > 0 {
		sort.Strings(unplaced)
		return nil, fmt.Errorf("these players fit no Elo event: %s", strings.Join(unplaced, ", "))
	}

	for _, cfg := range customSinglesEvents {
		var players []*playerDomain.Player
		for _, idStr := range cfg.PlayerIDs {
			if p, ok := playerCache[idStr]; ok && cfg.accepts(p) {
				players = append(players, p)
			}
		}
		if cfg.Name == "" {
			continue
		}
		tName := fmt.Sprintf("%s - %s", e.Name, cfg.Name)
		// Gender divisions on an unsplit event make the podium bonus follow the
		// division most entrants belong to.
		_ = createSubTourney(tName, "singles", cfg.Format, "open", "open", cfg.GroupPassCount, players, true, true)
	}

	if err := uc.tournamentRepo.Save(ctx, e); err != nil {
		return nil, err
	}

	var validTournamentIDs []string
	for _, tID := range existingTournamentIDs {
		if tID != "" {
			validTournamentIDs = append(validTournamentIDs, tID)
		}
	}
	if len(validTournamentIDs) > 0 {
		_ = uc.eventRepo.UpdateEventIDBulk(ctx, validTournamentIDs, e.ID)
	}

	// Reload the tournament with loaded events
	return uc.tournamentRepo.GetByID(ctx, e.ID)
}

type GetEventByIDUseCase struct {
	tournamentRepo tournamentDomain.Repository
}

func NewGetEventByIDUseCase(tournamentRepo tournamentDomain.Repository) *GetEventByIDUseCase {
	return &GetEventByIDUseCase{tournamentRepo: tournamentRepo}
}

func (uc *GetEventByIDUseCase) Execute(ctx context.Context, idStr string) (*tournamentDomain.Tournament, error) {
	return uc.tournamentRepo.GetByIDDeep(ctx, idStr)
}

type GetAllEventsUseCase struct {
	tournamentRepo tournamentDomain.Repository
}

func NewGetAllEventsUseCase(tournamentRepo tournamentDomain.Repository) *GetAllEventsUseCase {
	return &GetAllEventsUseCase{tournamentRepo: tournamentRepo}
}

func (uc *GetAllEventsUseCase) Execute(ctx context.Context) ([]*tournamentDomain.Tournament, error) {
	return uc.tournamentRepo.GetAll(ctx)
}

type DeleteEventUseCase struct {
	tournamentRepo tournamentDomain.Repository
}

func NewDeleteEventUseCase(tournamentRepo tournamentDomain.Repository) *DeleteEventUseCase {
	return &DeleteEventUseCase{tournamentRepo: tournamentRepo}
}

func (uc *DeleteEventUseCase) Execute(ctx context.Context, idStr string) error {
	return uc.tournamentRepo.Delete(ctx, idStr)
}

func (uc *DeleteEventUseCase) ExecuteBulk(ctx context.Context, idStrs []string) error {
	return uc.tournamentRepo.DeleteEvents(ctx, idStrs)
}

// ── Update ──────────────────────────────────────────────────────────────────

type UpdateEventUseCase struct {
	tournamentRepo tournamentDomain.Repository
}

func NewUpdateEventUseCase(tournamentRepo tournamentDomain.Repository) *UpdateEventUseCase {
	return &UpdateEventUseCase{tournamentRepo: tournamentRepo}
}

func (uc *UpdateEventUseCase) Execute(ctx context.Context, idStr, name, startDateStr, endDateStr string, numTables int, tablePriorities map[string][]int, federationEndorsed, includeIDPhotosInReport bool) (*tournamentDomain.Tournament, error) {
	e, err := uc.tournamentRepo.GetByID(ctx, idStr)
	if err != nil {
		return nil, err
	}
	if name != "" {
		e.Name = name
	}
	if startDateStr != "" {
		if t, err := time.Parse("2006-01-02", startDateStr); err == nil {
			e.StartDate = t
		}
	}
	if endDateStr != "" {
		if t, err := time.Parse("2006-01-02", endDateStr); err == nil {
			e.EndDate = t
		}
	}
	if numTables > 0 {
		e.NumTables = numTables
	}
	if tablePriorities != nil {
		e.TablePriorities = tablePriorities
	}
	e.FederationEndorsed = federationEndorsed
	e.IncludeIDPhotosInReport = includeIDPhotosInReport
	if err := uc.tournamentRepo.Update(ctx, e); err != nil {
		return nil, fmt.Errorf("failed to update tournament: %w", err)
	}
	return e, nil
}
