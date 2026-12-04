package event

import (
	"context"
	"errors"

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
	season := t.StartDate.Year()
	if season-p.Birthdate.Year() < youngestPlausibleAge {
		return p, nil, ErrSuspectBirthdate
	}
	category := subEventDomain.OwnAgeCategory(p, season)
	if category == "" {
		return p, nil, ErrNoYouthCategory
	}
	sex := "men"
	if p.Gender == "F" {
		sex = "women"
	}
	for _, e := range t.Events {
		if e.Type != "singles" || e.AgeCategory != category || e.EventCategory != sex || e.Status == "finished" {
			continue
		}
		for _, existing := range e.Participants {
			if existing.ID == p.ID {
				return p, e, ErrAlreadyEnrolled
			}
		}
		return p, e, uc.enroll.Execute(ctx, e.ID, p.ID)
	}
	return p, nil, ErrNoMatchingEvent
}
