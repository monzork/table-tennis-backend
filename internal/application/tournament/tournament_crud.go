package tournament

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	divisionDomain "table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/errs"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentdomain "table-tennis-backend/internal/domain/tournament"

	"golang.org/x/sync/errgroup"
)

type CategoryConfig struct {
	Auto           bool
	Format         string
	GroupPassCount int
	PlayerIDs      []string
	// AgeCategories lists which age tiers this category should generate
	// child events for -- "open" (the default, adult/no age limit) plus
	// any of "u11"/"u13"/"u15"/"u17". A nil/empty slice is normalized to
	// ["open"] by processCategory, so every existing caller keeps today's
	// exact behavior unless it opts into age tiers explicitly. "open" is
	// always included even if the caller only lists youth tiers, since
	// dropping the adult event entirely is never implied by picking one or
	// more youth brackets.
	AgeCategories []string
	// YouthOnly drops the implicit "open" tier: only the listed youth
	// brackets are generated.
	YouthOnly bool
}

// normalizedAgeCategories returns cfg.AgeCategories with "open" guaranteed
// present (defaulting to just ["open"] when empty), deduplicated, in a
// stable order (event.OrderedAgeCategories) so generated child events are
// always created youngest-to-oldest.
func normalizedAgeCategories(cfg CategoryConfig) []string {
	requested := make(map[string]bool, len(cfg.AgeCategories)+1)
	requested["open"] = !cfg.YouthOnly
	for _, ac := range cfg.AgeCategories {
		if ac != "" {
			requested[ac] = true
		}
	}
	var out []string
	for _, ac := range eventdomain.OrderedAgeCategories {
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

// Category names one of the preset competitions. The value is also the suffix
// of its fields in the creation form.
type Category string

const (
	SinglesMen   Category = "SinglesMen"
	SinglesWomen Category = "SinglesWomen"
	DoublesMen   Category = "DoublesMen"
	DoublesWomen Category = "DoublesWomen"
	DoublesMixed Category = "DoublesMixed"
	TeamsMen     Category = "TeamsMen"
	TeamsWomen   Category = "TeamsWomen"
	TeamsMixed   Category = "TeamsMixed"
	SinglesOpen  Category = "SinglesOpen"
)

// Categories are all the categories a tournament can be created with.
var Categories = []Category{SinglesMen, SinglesWomen, DoublesMen, DoublesWomen, DoublesMixed, TeamsMen, TeamsWomen, TeamsMixed, SinglesOpen}

// defaultFormat is how a category is played when no format is chosen.
func (c Category) defaultFormat() string {
	switch c {
	case DoublesMen, DoublesWomen, DoublesMixed:
		return "elimination"
	case TeamsMen, TeamsWomen, TeamsMixed:
		return "round_robin"
	}
	return "groups_elimination"
}

// categories applies the default formats and youth brackets to what was asked.
// A youth bracket makes empty boys' and girls' singles (players are added from
// the tournament page), without an Open event unless that singles was ticked.
func (cmd CreateTournamentCommand) categories() map[Category]CategoryConfig {
	out := make(map[Category]CategoryConfig, len(cmd.Categories))
	for category, cfg := range cmd.Categories {
		out[category] = cfg
	}
	if len(cmd.YouthCategories) > 0 {
		for _, category := range []Category{SinglesMen, SinglesWomen} {
			cfg := out[category]
			if !cfg.Auto {
				cfg.Auto, cfg.YouthOnly, cfg.PlayerIDs, cfg.AgeCategories = true, true, nil, nil
			}
			cfg.AgeCategories = append(slices.Clone(cfg.AgeCategories), cmd.YouthCategories...)
			out[category] = cfg
		}
	}
	for category, cfg := range out {
		if cfg.Format == "" {
			cfg.Format = category.defaultFormat()
			out[category] = cfg
		}
	}
	return out
}

// categories fixes what each Category creates, in creation order.
var categories = []struct {
	key                Category
	label, typ, gender string
}{
	{SinglesMen, "Men's Singles", "singles", "M"},
	{SinglesWomen, "Women's Singles", "singles", "F"},
	{DoublesMen, "Men's Doubles", "doubles", "M"},
	{DoublesWomen, "Women's Doubles", "doubles", "F"},
	{DoublesMixed, "Mixed Doubles", "doubles", ""},
	{TeamsMen, "Men's Teams", "teams", "M"},
	{TeamsWomen, "Women's Teams", "teams", "F"},
	{TeamsMixed, "Mixed Teams", "teams", ""},
	{SinglesOpen, "Open Singles", "singles", ""},
}

// CreateTournamentCommand is everything needed to create a tournament and its
// events. Categories left out are not created.
type CreateTournamentCommand struct {
	Name        string
	DivisionIDs []string
	SkipElo     bool
	StartDate   string // 2006-01-02
	EndDate     string // 2006-01-02
	Categories  map[Category]CategoryConfig
	// YouthCategories adds boys' and girls' singles for these age brackets.
	YouthCategories []string
	CustomEvents    []CustomEventConfig
	// ExistingEventIDs are events to move under the new tournament.
	ExistingEventIDs []string
}

// CustomEventConfig defines one manually-named child event with a hand-picked
// player roster, bypassing gender/division auto-grouping entirely.
type CustomEventConfig struct {
	Name           string
	Format         string
	GroupPassCount int
	PlayerIDs      []string
	// Range, when limited, turns PlayerIDs into a pool the event takes from.
	Range eventdomain.EloRange
	// SharedPool, when given, is that pool: a limited range takes from the
	// tournament's players instead of those picked for this event.
	SharedPool []string
}

func (c CustomEventConfig) withPool() CustomEventConfig {
	if c.Range.Limited() && c.SharedPool != nil {
		c.PlayerIDs = c.SharedPool
	}
	return c
}

type CreateTournamentUseCase struct {
	tournamentRepo tournamentdomain.Repository
	eventRepo      eventdomain.Repository
	playerRepo     playerDomain.Repository
	divisionRepo   divisionDomain.Repository
}

func NewCreateTournamentUseCase(
	tournamentRepo tournamentdomain.Repository,
	eventRepo eventdomain.Repository,
	playerRepo playerDomain.Repository,
	divisionRepo divisionDomain.Repository,
) *CreateTournamentUseCase {
	return &CreateTournamentUseCase{
		tournamentRepo: tournamentRepo,
		eventRepo:      eventRepo,
		playerRepo:     playerRepo,
		divisionRepo:   divisionRepo,
	}
}

func (uc *CreateTournamentUseCase) Execute(ctx context.Context, cmd CreateTournamentCommand) (*tournamentdomain.Tournament, error) {
	cmd.Categories = cmd.categories()
	start, err := time.Parse("2006-01-02", cmd.StartDate)
	if err != nil {
		return nil, errs.Invalid("invalid start date: %w", err)
	}
	end, err := time.Parse("2006-01-02", cmd.EndDate)
	if err != nil {
		return nil, errs.Invalid("invalid end date: %w", err)
	}

	e, err := tournamentdomain.NewTournament(idgen.Generate(), cmd.Name, cmd.DivisionIDs, cmd.SkipElo, start, end)
	if err != nil {
		return nil, err
	}

	for i := range cmd.CustomEvents {
		cmd.CustomEvents[i] = cmd.CustomEvents[i].withPool()
	}

	// Collect all unique player IDs across all categories to load them at once.
	allIDSet := make(map[string]bool)
	for _, cfg := range cmd.Categories {
		if !cfg.Auto {
			continue
		}
		for _, idStr := range cfg.PlayerIDs {
			if idStr != "" {
				allIDSet[idStr] = true
			}
		}
	}
	for _, cfg := range cmd.CustomEvents {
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

	// The divisions and the players do not depend on each other, so they load together.
	var allDivisions []*divisionDomain.Division
	var loaded []*playerDomain.Player
	reads, readCtx := errgroup.WithContext(ctx)
	if !cmd.SkipElo && len(cmd.DivisionIDs) > 0 {
		reads.Go(func() (err error) {
			if allDivisions, err = uc.divisionRepo.GetAll(readCtx); err != nil {
				return fmt.Errorf("failed to fetch divisions: %w", err)
			}
			return nil
		})
	}
	if len(allIDs) > 0 {
		reads.Go(func() (err error) {
			if loaded, err = uc.playerRepo.GetByIDs(readCtx, allIDs); err != nil {
				return fmt.Errorf("failed to load players: %w", err)
			}
			return nil
		})
	}
	if err := reads.Wait(); err != nil {
		return nil, err
	}

	var divs []*divisionDomain.Division
	for _, did := range cmd.DivisionIDs {
		if cmd.SkipElo || did == "" || did == "none" {
			continue
		}
		i := slices.IndexFunc(allDivisions, func(d *divisionDomain.Division) bool { return d.ID == did })
		if i < 0 {
			return nil, fmt.Errorf("failed to fetch division: %s not found", did)
		}
		divs = append(divs, allDivisions[i])
	}
	playerCache := make(map[string]*playerDomain.Player, len(loaded))
	for _, p := range loaded {
		playerCache[p.ID] = p
	}

	// Helper to create a event under this tournament
	createSubTourney := func(tName string, tType string, tFormat string, category string, ageCategory string, groupPassCount int, players []*playerDomain.Player, skipDivisionSplit bool, useGenderDivisions bool) error {
		t, err := eventdomain.NewEvent(idgen.Generate(), tName, tType, tFormat, category, ageCategory, start, end, []eventdomain.Rule{}, groupPassCount, players, false)
		if err != nil {
			return fmt.Errorf("%s: %w", tName, err)
		}
		t.TournamentID = &e.ID
		t.SkipElo = cmd.SkipElo
		t.NumTables = e.NumTables
		t.SkipDivisionSplit = skipDivisionSplit
		t.UseGenderDivisions = useGenderDivisions
		e.Events = append(e.Events, t)
		return nil
	}

	// Resolve picked IDs against the loaded players; unknown IDs are ignored.
	picked := func(ids []string) []*playerDomain.Player {
		var players []*playerDomain.Player
		for _, id := range ids {
			if p, ok := playerCache[id]; ok {
				players = append(players, p)
			}
		}
		return players
	}

	processCategory := func(cfg CategoryConfig, suffix, tType, categoryGender string) error {
		if !cfg.Auto {
			return nil
		}

		var catArg string
		if categoryGender == "M" {
			catArg = "men"
		} else if categoryGender == "F" {
			catArg = "women"
		} else {
			catArg = "open"
			if tType == "doubles" {
				catArg = "mixed"
			}
		}

		for _, ageCategory := range normalizedAgeCategories(cfg) {
			ageSuffix := suffix
			if ageCategory != "open" {
				ageSuffix = fmt.Sprintf("%s (%s)", suffix, ageCategoryLabel(ageCategory))
			}

			// divs stays empty when Elo is skipped, so no band filter applies then.
			eligibility := eventdomain.Eligibility{Gender: categoryGender, AgeCategory: ageCategory, Year: start.Year(), Doubles: tType == "doubles"}
			allCatPlayers := eligibility.Players(picked(cfg.PlayerIDs), divs)

			if cmd.SkipElo || len(divs) == 0 || len(allCatPlayers) == 0 {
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
				if err := createSubTourney(tName, tType, cfg.Format, catArg, ageCategory, cfg.GroupPassCount, allCatPlayers, len(divs) == 0, useGenderDivisions); err != nil {
					return err
				}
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

					divPlayers := eligibility.InDivision(allCatPlayers, div)

					if len(divPlayers) > 0 {
						tName := fmt.Sprintf("%s - %s (%s)", e.Name, ageSuffix, div.Name)
						useGenderDivisions := div.Gender != "" && !strings.EqualFold(div.Gender, "both")
						if err := createSubTourney(tName, tType, cfg.Format, catArg, ageCategory, cfg.GroupPassCount, divPlayers, false, useGenderDivisions); err != nil {
							return err
						}
					}
				}
			}
		}
		return nil
	}

	for _, c := range categories {
		if err := processCategory(cmd.Categories[c.key], c.label, c.typ, c.gender); err != nil {
			return nil, err
		}
	}

	var selections []eventdomain.EloSelection
	for _, cfg := range cmd.CustomEvents {
		if cfg.Name == "" || !cfg.Range.Limited() {
			continue
		}
		if err := cfg.Range.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", cfg.Name, err)
		}
		selections = append(selections, eventdomain.EloSelection{Range: cfg.Range, Pool: picked(cfg.PlayerIDs)})
	}
	if unplaced := eventdomain.UnplacedPlayers(selections); len(unplaced) > 0 {
		names := make([]string, len(unplaced))
		for i, p := range unplaced {
			names[i] = fmt.Sprintf("%s %s (%d)", p.FirstName, p.LastName, p.SinglesElo)
		}
		sort.Strings(names)
		return nil, errs.Invalid("these players fit no Elo event: %s", strings.Join(names, ", "))
	}

	for _, cfg := range cmd.CustomEvents {
		var players []*playerDomain.Player
		for _, p := range picked(cfg.PlayerIDs) {
			if cfg.Range.Accepts(p) {
				players = append(players, p)
			}
		}
		if cfg.Name == "" {
			continue
		}
		tName := fmt.Sprintf("%s - %s", e.Name, cfg.Name)
		if err := createSubTourney(tName, "singles", cfg.Format, "open", "open", cfg.GroupPassCount, players, false, false); err != nil {
			return nil, err
		}
		e.Events[len(e.Events)-1].MarkMixedDivisions()
	}

	if err := uc.tournamentRepo.Save(ctx, e); err != nil {
		return nil, err
	}

	var validTournamentIDs []string
	for _, tID := range cmd.ExistingEventIDs {
		if tID != "" {
			validTournamentIDs = append(validTournamentIDs, tID)
		}
	}
	if len(validTournamentIDs) > 0 {
		if err := uc.eventRepo.UpdateEventIDBulk(ctx, validTournamentIDs, e.ID); err != nil {
			return nil, err
		}
	}

	// What was just built is what is stored, unless existing events were moved in.
	if len(validTournamentIDs) == 0 {
		return e, nil
	}
	return uc.tournamentRepo.GetByID(ctx, e.ID)
}

type GetTournamentByIDUseCase struct {
	tournamentRepo tournamentdomain.Repository
}

func NewGetTournamentByIDUseCase(tournamentRepo tournamentdomain.Repository) *GetTournamentByIDUseCase {
	return &GetTournamentByIDUseCase{tournamentRepo: tournamentRepo}
}

func (uc *GetTournamentByIDUseCase) Execute(ctx context.Context, idStr string) (*tournamentdomain.Tournament, error) {
	return uc.tournamentRepo.GetByIDDeep(ctx, idStr)
}

type GetAllTournamentsUseCase struct {
	tournamentRepo tournamentdomain.Repository
}

func NewGetAllTournamentsUseCase(tournamentRepo tournamentdomain.Repository) *GetAllTournamentsUseCase {
	return &GetAllTournamentsUseCase{tournamentRepo: tournamentRepo}
}

func (uc *GetAllTournamentsUseCase) Execute(ctx context.Context) ([]*tournamentdomain.Tournament, error) {
	return uc.tournamentRepo.GetAll(ctx)
}

type DeleteTournamentUseCase struct {
	tournamentRepo tournamentdomain.Repository
}

func NewDeleteTournamentUseCase(tournamentRepo tournamentdomain.Repository) *DeleteTournamentUseCase {
	return &DeleteTournamentUseCase{tournamentRepo: tournamentRepo}
}

func (uc *DeleteTournamentUseCase) Execute(ctx context.Context, idStr string) error {
	return uc.tournamentRepo.Delete(ctx, idStr)
}

func (uc *DeleteTournamentUseCase) ExecuteBulk(ctx context.Context, idStrs []string) error {
	return uc.tournamentRepo.DeleteEvents(ctx, idStrs)
}

// ── Update ──────────────────────────────────────────────────────────────────

type UpdateTournamentUseCase struct {
	tournamentRepo tournamentdomain.Repository
}

func NewUpdateTournamentUseCase(tournamentRepo tournamentdomain.Repository) *UpdateTournamentUseCase {
	return &UpdateTournamentUseCase{tournamentRepo: tournamentRepo}
}

func (uc *UpdateTournamentUseCase) Execute(ctx context.Context, idStr, name, startDateStr, endDateStr string, numTables int, tablePriorities map[string][]int, federationEndorsed, includeIDPhotosInReport bool) (*tournamentdomain.Tournament, error) {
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
