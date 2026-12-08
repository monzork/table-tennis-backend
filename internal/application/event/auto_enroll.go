package event

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"table-tennis-backend/internal/domain/errs"

	subEventDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentDomain "table-tennis-backend/internal/domain/tournament"
)

var (
	ErrSuspectBirthdate = errors.New("player's birthdate looks wrong, fix it first")
	ErrNoMatchingEvent  = errors.New("this tournament has no open singles event for the player's category and sex")
	ErrAlreadyEnrolled  = errs.Invalid("player is already in that event")
	ErrWomenOnly        = errs.Invalid("only women may enter a women's event")
	ErrAgeNotEligible   = errs.Invalid("player is too old for that event")
)

// youngestPlausibleAge guards against placeholder birthdates (a "newborn"
// would otherwise land in U11).
const youngestPlausibleAge = 4

// youthCategory returns p's own age category for the season. "Youth" in this
// file means any age-limited category, adult groups included.
func youthCategory(p *playerDomain.Player, season int) (string, error) {
	if season-p.Birthdate.Year() < youngestPlausibleAge {
		return "", ErrSuspectBirthdate
	}
	return subEventDomain.OwnAgeCategory(p, season), nil
}

// EnrollCandidate is a player offered in the tournament page's sign-up box.
type EnrollCandidate struct {
	*playerDomain.Player
	Category string // own age category, "" if the birthdate looks wrong
	// Auto means the player can be placed without picking an event.
	Auto bool
	// EnrolledIn is the age category of the youth event they are already in,
	// "" if none.
	EnrolledIn string
	EventIDs   string // space-separated singles events they are in
}

func openSingles(e *subEventDomain.Event) bool {
	return e.Type == "singles" && e.Status != subEventDomain.StatusFinished
}

func isEntered(e *subEventDomain.Event, playerID string) bool {
	return slices.ContainsFunc(e.Participants, func(p *playerDomain.Player) bool { return p.ID == playerID })
}

// youthEvent returns the tournament's unfinished singles event for p's sex in
// the category, or nil.
func youthEvent(t *tournamentDomain.Tournament, p *playerDomain.Player, category string) *subEventDomain.Event {
	sex := "men"
	if p.Gender == "F" {
		sex = "women"
	}
	for _, e := range t.Events {
		if e.Type == "singles" && e.AgeCategory == category && e.EventCategory == sex && e.Status != subEventDomain.StatusFinished {
			return e
		}
	}
	return nil
}

// youthEnrollment returns the youth event of the tournament the player is
// already in, or nil.
func youthEnrollment(t *tournamentDomain.Tournament, playerID string) *subEventDomain.Event {
	for _, e := range t.Events {
		if e.AgeCategory != "" && e.AgeCategory != "open" && isEntered(e, playerID) {
			return e
		}
	}
	return nil
}

// EnrollOptions returns what the sign-up box offers: the youth brackets the
// tournament runs, youngest first (these allow automatic placement), the open
// singles events, and every player by name.
func EnrollOptions(t *tournamentDomain.Tournament, players []*playerDomain.Player) ([]string, []*subEventDomain.Event, []EnrollCandidate) {
	var categories []string
	for _, c := range subEventDomain.OrderedAgeCategories {
		if c != "open" && slices.ContainsFunc(t.Events, func(e *subEventDomain.Event) bool { return openSingles(e) && e.AgeCategory == c }) {
			categories = append(categories, c)
		}
	}
	var events []*subEventDomain.Event
	for _, e := range t.Events {
		if openSingles(e) {
			events = append(events, e)
		}
	}
	if len(events) == 0 {
		return nil, nil, nil
	}
	out := make([]EnrollCandidate, 0, len(players))
	for _, p := range players {
		c := EnrollCandidate{Player: p}
		if category, err := youthCategory(p, t.StartDate.Year()); err == nil {
			c.Category = category
			if e := youthEnrollment(t, p.ID); e != nil {
				c.EnrolledIn = e.AgeCategory
			}
			c.Auto = c.EnrolledIn != "" || youthEvent(t, p, category) != nil
		}
		var ids []string
		for _, e := range events {
			if isEntered(e, p.ID) {
				ids = append(ids, e.ID)
			}
		}
		c.EventIDs = strings.Join(ids, " ")
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b EnrollCandidate) int {
		return cmp.Or(cmp.Compare(a.FirstName, b.FirstName), cmp.Compare(a.LastName, b.LastName))
	})
	return categories, events, out
}

// AutoEnrollUseCase enters a player into the tournament's youth singles event
// matching their sex and own (youngest eligible) age category.
type AutoEnrollUseCase struct {
	tournaments tournamentDomain.Repository
	players     playerDomain.Repository
	enroll      *EnrollPlayerUseCase
	draw        groupDrawer // set by WithGroupDraw
}

type groupDrawer interface {
	Execute(ctx context.Context, eventID string) error
}

// WithGroupDraw redraws the groups of every event that gained players, once
// per event after the whole batch: a redraw per player would run several over
// each other. Pass an enroll use case without a dispatcher alongside this.
func (uc *AutoEnrollUseCase) WithGroupDraw(d groupDrawer) *AutoEnrollUseCase {
	uc.draw = d
	return uc
}

func NewAutoEnrollUseCase(t tournamentDomain.Repository, p playerDomain.Repository, e *EnrollPlayerUseCase) *AutoEnrollUseCase {
	return &AutoEnrollUseCase{tournaments: t, players: p, enroll: e}
}

// AutoEnrollResult is what happened to one requested player. Err is nil when
// they were entered into Event.
type AutoEnrollResult struct {
	Player *playerDomain.Player // nil if unknown
	Event  *subEventDomain.Event
	Err    error
	// NotDrawn means they were entered but the groups could not be redrawn
	// (matches already started, or the seeding is locked).
	NotDrawn bool
}

// Execute enters each player into their event; one player failing does not stop
// the rest. The error is only for an unreadable tournament.
func (uc *AutoEnrollUseCase) Execute(ctx context.Context, tournamentID string, playerIDs []string) ([]AutoEnrollResult, error) {
	t, err := uc.tournaments.GetByIDDeep(ctx, tournamentID)
	if err != nil {
		return nil, err
	}
	results := make([]AutoEnrollResult, 0, len(playerIDs))
	for _, id := range playerIDs {
		results = append(results, uc.enrollOne(ctx, t, id))
	}
	return uc.redraw(ctx, results), nil
}

// ExecuteInto enters the players into the event the admin picked, which must be
// an unfinished singles event of the tournament.
func (uc *AutoEnrollUseCase) ExecuteInto(ctx context.Context, tournamentID, eventID string, playerIDs []string) ([]AutoEnrollResult, error) {
	t, err := uc.tournaments.GetByIDDeep(ctx, tournamentID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(t.Events, func(e *subEventDomain.Event) bool { return e.ID == eventID && openSingles(e) })
	if i < 0 {
		return nil, ErrNoMatchingEvent
	}
	results := make([]AutoEnrollResult, 0, len(playerIDs))
	for _, id := range playerIDs {
		results = append(results, uc.enrollInto(ctx, t.Events[i], id))
	}
	return uc.redraw(ctx, results), nil
}

func (uc *AutoEnrollUseCase) enrollInto(ctx context.Context, e *subEventDomain.Event, playerID string) AutoEnrollResult {
	p, err := uc.players.GetById(ctx, playerID)
	if err != nil {
		return AutoEnrollResult{Err: err}
	}
	r := AutoEnrollResult{Player: p, Event: e}
	switch {
	case isEntered(e, p.ID):
		r.Err = ErrAlreadyEnrolled
	case !subEventDomain.GenderAllowed(e.EventCategory, p.Gender):
		r.Err = ErrWomenOnly
	case !subEventDomain.IsAgeEligible(p, e.AgeCategory, e.StartDate.Year()):
		r.Err = ErrAgeNotEligible
	default:
		if r.Err = uc.enroll.Execute(ctx, e.ID, p.ID); r.Err == nil {
			e.Participants = append(e.Participants, p)
		}
	}
	return r
}

func (uc *AutoEnrollUseCase) redraw(ctx context.Context, results []AutoEnrollResult) []AutoEnrollResult {
	if uc.draw == nil {
		return results
	}
	drawn := map[string]error{}
	for i, r := range results {
		if r.Err != nil {
			continue
		}
		if _, done := drawn[r.Event.ID]; !done {
			drawn[r.Event.ID] = uc.draw.Execute(ctx, r.Event.ID)
		}
		results[i].NotDrawn = drawn[r.Event.ID] != nil
	}
	return results
}

func (uc *AutoEnrollUseCase) enrollOne(ctx context.Context, t *tournamentDomain.Tournament, playerID string) AutoEnrollResult {
	p, err := uc.players.GetById(ctx, playerID)
	if err != nil {
		return AutoEnrollResult{Err: err}
	}
	r := AutoEnrollResult{Player: p}
	if r.Event = youthEnrollment(t, p.ID); r.Event != nil {
		r.Err = ErrAlreadyEnrolled
		return r
	}
	category, err := youthCategory(p, t.StartDate.Year())
	if err != nil {
		r.Err = err
		return r
	}
	if r.Event = youthEvent(t, p, category); r.Event == nil {
		r.Err = ErrNoMatchingEvent
	} else if r.Err = uc.enroll.Execute(ctx, r.Event.ID, p.ID); r.Err == nil {
		r.Event.Participants = append(r.Event.Participants, p) // a repeated ID is "already in"
	}
	return r
}
