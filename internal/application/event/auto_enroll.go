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

// YouthCandidates returns the youth brackets the tournament runs, youngest
// first, and by name the players it has an event for.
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
		if c, err := youthCategory(p, t.StartDate.Year()); err == nil && youthEvent(t, p, c) != nil {
			out = append(out, YouthCandidate{p, c})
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
}

func NewAutoEnrollUseCase(t tournamentDomain.Repository, p playerDomain.Repository, e *EnrollPlayerUseCase) *AutoEnrollUseCase {
	return &AutoEnrollUseCase{tournaments: t, players: p, enroll: e}
}

// Execute returns the player and the event they were entered into.
func (uc *AutoEnrollUseCase) Execute(ctx context.Context, tournamentID, playerID string) (*playerDomain.Player, *subEventDomain.Event, error) {
	t, err := uc.tournaments.GetByIDDeep(ctx, tournamentID)
	if err != nil {
		return nil, nil, err
	}
	p, err := uc.players.GetById(ctx, playerID)
	if err != nil {
		return nil, nil, err
	}
	category, err := youthCategory(p, t.StartDate.Year())
	if err != nil {
		return p, nil, err
	}
	e := youthEvent(t, p, category)
	if e == nil {
		return p, nil, ErrNoMatchingEvent
	}
	for _, existing := range e.Participants {
		if existing.ID == p.ID {
			return p, e, ErrAlreadyEnrolled
		}
	}
	return p, e, uc.enroll.Execute(ctx, e.ID, p.ID)
}
