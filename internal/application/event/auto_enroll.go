package event

import (
	"cmp"
	"context"
	"errors"
	"slices"

	subEventDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentDomain "table-tennis-backend/internal/domain/tournament"
)

var (
	ErrNoYouthCategory  = errors.New("player is too old for the youth categories")
	ErrSuspectBirthdate = errors.New("player's birthdate looks wrong, fix it first")
	ErrNoMatchingEvent  = errors.New("this tournament has no open singles event for the player's category and sex")
	ErrAlreadyEnrolled  = errors.New("player is already in that event")
)

// youngestPlausibleAge guards against placeholder birthdates (a "newborn"
// would otherwise land in U11).
const youngestPlausibleAge = 4

// youthCategory returns p's own youth bracket for the season, or why p has none.
func youthCategory(p *playerDomain.Player, season int) (string, error) {
	if season-p.Birthdate.Year() < youngestPlausibleAge {
		return "", ErrSuspectBirthdate
	}
	if c := subEventDomain.OwnAgeCategory(p, season); c != "" {
		return c, nil
	}
	return "", ErrNoYouthCategory
}

// YouthCandidate is a player who can be auto-enrolled, with their bracket.
type YouthCandidate struct {
	*playerDomain.Player
	Category string
	// EnrolledIn is the age category of the youth event they are already in,
	// "" if none.
	EnrolledIn string
}

// youthEvent returns the tournament's unfinished singles event for p's sex in
// the category, or nil.
func youthEvent(t *tournamentDomain.Tournament, p *playerDomain.Player, category string) *subEventDomain.Event {
	sex := "men"
	if p.Gender == "F" {
		sex = "women"
	}
	for _, e := range t.Events {
		if e.Type == "singles" && e.AgeCategory == category && e.EventCategory == sex && e.Status != "finished" {
			return e
		}
	}
	return nil
}

// youthEnrollment returns the youth event of the tournament the player is
// already in, or nil.
func youthEnrollment(t *tournamentDomain.Tournament, playerID string) *subEventDomain.Event {
	for _, e := range t.Events {
		if e.AgeCategory != "" && e.AgeCategory != "open" &&
			slices.ContainsFunc(e.Participants, func(p *playerDomain.Player) bool { return p.ID == playerID }) {
			return e
		}
	}
	return nil
}

// YouthCandidates returns the youth brackets the tournament runs, youngest
// first, and by name the players who are in one or can be added to one.
func YouthCandidates(t *tournamentDomain.Tournament, players []*playerDomain.Player) ([]string, []YouthCandidate) {
	var categories []string
	for _, c := range subEventDomain.OrderedAgeCategories {
		if c != "open" && slices.ContainsFunc(t.Events, func(e *subEventDomain.Event) bool {
			return e.Type == "singles" && e.AgeCategory == c && e.Status != "finished"
		}) {
			categories = append(categories, c)
		}
	}
	var out []YouthCandidate
	for _, p := range players {
		c, err := youthCategory(p, t.StartDate.Year())
		if err != nil {
			continue
		}
		var enrolledIn string
		if e := youthEnrollment(t, p.ID); e != nil {
			enrolledIn = e.AgeCategory
		}
		if enrolledIn != "" || youthEvent(t, p, c) != nil {
			out = append(out, YouthCandidate{p, c, enrolledIn})
		}
	}
	slices.SortFunc(out, func(a, b YouthCandidate) int {
		return cmp.Or(cmp.Compare(a.FirstName, b.FirstName), cmp.Compare(a.LastName, b.LastName))
	})
	return categories, out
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
	if uc.draw == nil {
		return results, nil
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
	return results, nil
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
