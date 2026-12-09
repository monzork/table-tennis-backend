package tournament

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sync/errgroup"
	"slices"
	"strings"
	"time"

	"table-tennis-backend/internal/domain/errs"

	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	tournamentdomain "table-tennis-backend/internal/domain/tournament"
)

var (
	ErrEventNotEmpty   = errs.Invalid("cannot remove an event that has players, teams or matches")
	ErrEventHasPlay    = errs.Invalid("cannot change an event once play has started or its seeding is locked")
	ErrRankingHasPlay  = errs.Invalid("cannot change Elo ranking once an event is finished")
	ErrInvalidDivision = errors.New("pick at least one division for a ranked tournament")
)

// EventCategories are the open-age categories a tournament can be given.
// OfferedEvent is an event a tournament can add from the edit form.
type OfferedEvent struct{ Key, Type, Category, Name string }

var EventCategories = []OfferedEvent{
	{"singlesMen", "singles", "men", "Men's Singles"},
	{"singlesWomen", "singles", "women", "Women's Singles"},
	{"singlesOpen", "singles", "open", "Open Singles"},
	{"doublesMen", "doubles", "men", "Men's Doubles"},
	{"doublesWomen", "doubles", "women", "Women's Doubles"},
	{"doublesMixed", "doubles", "mixed", "Mixed Doubles"},
	{"teamsMen", "teams", "men", "Men's Teams"},
	{"teamsWomen", "teams", "women", "Women's Teams"},
	{"teamsMixed", "teams", "open", "Mixed Teams"},
}

// YouthAges returns the youth brackets that have a singles event.
func YouthAges(t *tournamentdomain.Tournament) map[string]bool {
	ages := map[string]bool{}
	for _, e := range t.Events {
		if e.Type == "singles" && e.AgeCategory != "" && e.AgeCategory != "open" {
			ages[e.AgeCategory] = true
		}
	}
	return ages
}

// MissingCategories lists the adult events the tournament could still add.
func MissingCategories(t *tournamentdomain.Tournament) []OfferedEvent {
	existing := map[string]bool{}
	for _, e := range t.Events {
		if e.AgeCategory != "" && e.AgeCategory != "open" {
			continue
		}
		existing[e.Type+":"+e.EventCategory] = true
		// Mixed doubles used to be stored as "open".
		if e.Type == "doubles" && e.EventCategory == "open" {
			existing["doubles:mixed"] = true
		}
	}
	var missing []OfferedEvent
	for _, c := range EventCategories {
		if !existing[c.Type+":"+c.Category] {
			missing = append(missing, c)
		}
	}
	return missing
}

type EventChange struct {
	ID             string
	Format         string
	GroupPassCount int
	Remove         bool
}

// EditEventsCommand is the whole desired state of the edit form's events part.
type EditEventsCommand struct {
	TournamentID             string
	Name, StartDate, EndDate string
	NumTables                int
	SkipElo                  bool
	DivisionIDs              []string
	Youth                    []string // youth brackets that should exist
	Add                      []string // EventCategories keys to create
	Changes                  []EventChange
}

type EditTournamentEventsUseCase struct {
	tournamentRepo tournamentdomain.Repository
	eventRepo      eventdomain.Repository
	matchRepo      eventdomain.MatchRepository
}

func NewEditTournamentEventsUseCase(t tournamentdomain.Repository, e eventdomain.Repository, m eventdomain.MatchRepository) *EditTournamentEventsUseCase {
	return &EditTournamentEventsUseCase{tournamentRepo: t, eventRepo: e, matchRepo: m}
}

// Execute adds, removes and changes a tournament's events, and carries the
// tournament's new name, dates, tables and ranking down to them. Run it before
// UpdateTournamentUseCase: it needs the old values to know what each event inherited.
//
// ponytail: everything is checked before the first write, but the writes are
// not one transaction; wrap them in one if a half-applied edit ever shows up.
func (uc *EditTournamentEventsUseCase) Execute(ctx context.Context, cmd EditEventsCommand) error {
	parent, err := uc.tournamentRepo.GetByID(ctx, cmd.TournamentID)
	if err != nil {
		return err
	}
	divisions := cmd.DivisionIDs
	if cmd.SkipElo {
		divisions = []string{"none"}
	} else if len(divisions) == 0 {
		return ErrInvalidDivision
	}
	name, start, end, tables := parent.Name, parent.StartDate, parent.EndDate, parent.NumTables
	if cmd.Name != "" {
		name = cmd.Name
	}
	if d, err := time.Parse("2006-01-02", cmd.StartDate); err == nil {
		start = d
	}
	if d, err := time.Parse("2006-01-02", cmd.EndDate); err == nil {
		end = d
	}
	if cmd.NumTables > 0 {
		tables = cmd.NumTables
	}
	if end.Before(start) {
		return tournamentdomain.ErrInvalidTournamentDates
	}

	changes := map[string]EventChange{}
	for _, c := range cmd.Changes {
		changes[c.ID] = c
	}
	had := YouthAges(parent)

	var save, redraw []*eventdomain.Event
	var remove []string
	loaded := make([]*eventdomain.Event, len(parent.Events))
	reads, readCtx := errgroup.WithContext(ctx)
	reads.SetLimit(4) // each event is itself several queries at once
	for i, shallow := range parent.Events {
		reads.Go(func() (err error) {
			loaded[i], err = uc.eventRepo.GetByID(readCtx, shallow.ID)
			return err
		})
	}
	if err := reads.Wait(); err != nil {
		return err
	}
	for _, e := range loaded {
		empty := len(e.Participants) == 0 && len(e.Teams) == 0 && len(e.Matches) == 0
		c, listed := changes[e.ID]
		unticked := e.Type == "singles" && had[e.AgeCategory] && !slices.Contains(cmd.Youth, e.AgeCategory)
		if c.Remove || unticked {
			if !empty {
				return fmt.Errorf("%w: %s", ErrEventNotEmpty, e.Name)
			}
			remove = append(remove, e.ID)
			continue
		}

		dirty := false
		newFormat := listed && c.Format != "" && c.Format != e.Format
		newPass := listed && c.GroupPassCount > 0 && c.GroupPassCount != e.GroupPassCount
		if newFormat || newPass {
			active, err := uc.matchRepo.HasStartedOrFinishedMatches(ctx, e.ID)
			if err != nil {
				return err
			}
			if active || e.Status == eventdomain.StatusFinished || (newFormat && e.ManualSeedingLocked) {
				return fmt.Errorf("%w: %s", ErrEventHasPlay, e.Name)
			}
			if newFormat {
				e.Format = c.Format
				redraw = append(redraw, e)
			}
			if newPass {
				e.GroupPassCount = c.GroupPassCount
			}
			dirty = true
		}
		if cmd.SkipElo != parent.SkipElo {
			if e.Status == eventdomain.StatusFinished {
				return fmt.Errorf("%w: %s", ErrRankingHasPlay, e.Name)
			}
			e.SkipElo, dirty = cmd.SkipElo, true
		}
		// Only values the event still shares with the tournament follow it.
		if rest, ok := strings.CutPrefix(e.Name, parent.Name+" - "); ok && name != parent.Name {
			e.Name, dirty = name+" - "+rest, true
		}
		if !start.Equal(parent.StartDate) && sameDay(e.StartDate, parent.StartDate) {
			e.StartDate, dirty = start, true
		}
		if !end.Equal(parent.EndDate) && sameDay(e.EndDate, parent.EndDate) {
			e.EndDate, dirty = end, true
		}
		if tables != parent.NumTables && e.NumTables == parent.NumTables {
			e.NumTables, dirty = tables, true
		}
		if dirty {
			save = append(save, e)
		}
	}

	var create []*eventdomain.Event
	add := func(label, tType, category, age string) error {
		format := "groups_elimination"
		if tType == "doubles" {
			format = "elimination"
		} else if tType == "teams" {
			format = "round_robin"
		}
		e, err := eventdomain.NewEvent(idgen.Generate(), name+" - "+label, tType, format, category, age, start, end, []eventdomain.Rule{}, 2, nil, false)
		if err != nil {
			return err
		}
		e.TournamentID, e.SkipElo, e.NumTables = &parent.ID, cmd.SkipElo, tables
		create = append(create, e)
		return nil
	}
	for _, age := range eventdomain.OrderedAgeCategories {
		if age == "open" || had[age] || !slices.Contains(cmd.Youth, age) {
			continue
		}
		for _, c := range EventCategories[:2] {
			if err := add(fmt.Sprintf("%s (%s)", c.Name, ageCategoryLabel(age)), c.Type, c.Category, age); err != nil {
				return err
			}
		}
	}
	for _, c := range EventCategories {
		if slices.Contains(cmd.Add, c.Key) {
			if err := add(c.Name, c.Type, c.Category, "open"); err != nil {
				return err
			}
		}
	}

	for _, e := range redraw {
		if err := (&eventdomain.OpenBracketSnakeSeeder{}).AssignGroups(e); err != nil {
			return err
		}
		if err := uc.matchRepo.DeleteByEvent(ctx, e.ID); err != nil {
			return err
		}
	}
	for _, e := range save {
		if err := uc.eventRepo.Update(ctx, e); err != nil {
			return err
		}
	}
	for _, e := range create {
		if err := uc.eventRepo.Save(ctx, e); err != nil {
			return err
		}
	}
	for _, id := range remove {
		if err := uc.eventRepo.Delete(ctx, id); err != nil {
			return err
		}
	}
	parent.SkipElo, parent.DivisionIDs = cmd.SkipElo, divisions
	return uc.tournamentRepo.Update(ctx, parent)
}

func sameDay(a, b time.Time) bool { return a.Format("2006-01-02") == b.Format("2006-01-02") }
