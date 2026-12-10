package event

import (
	"context"

	"table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/application/leaderboard"
	divisionDomain "table-tennis-backend/internal/domain/division"
	eventdomain "table-tennis-backend/internal/domain/event"

	"golang.org/x/sync/errgroup"
)

// EditFormView holds all data required to render the event edit form.
type EditFormView struct {
	Event     *eventdomain.Event
	Players   any
	Divisions []*divisionDomain.Division
}

// GetEditFormViewUseCase orchestrates parallel fetching of event, players, and divisions
// for rendering the admin event edit form.
type GetEditFormViewUseCase struct {
	getByID       *GetEventByIDUseCase
	leaderboardUC *leaderboard.GetLeaderboardUseCase
	divisionUC    *division.DivisionUseCase
}

func NewGetEditFormViewUseCase(
	getByID *GetEventByIDUseCase,
	leaderboardUC *leaderboard.GetLeaderboardUseCase,
	divisionUC *division.DivisionUseCase,
) *GetEditFormViewUseCase {
	return &GetEditFormViewUseCase{
		getByID:       getByID,
		leaderboardUC: leaderboardUC,
		divisionUC:    divisionUC,
	}
}

func (uc *GetEditFormViewUseCase) Execute(ctx context.Context, id string) (*EditFormView, error) {
	var (
		ev        *eventdomain.Event
		players   any
		divisions []*divisionDomain.Division
	)
	eg, egCtx := errgroup.WithContext(ctx)
	eg.Go(func() (err error) { ev, err = uc.getByID.Execute(egCtx, id); return })
	eg.Go(func() (err error) { players, err = uc.leaderboardUC.ExecuteSingles(egCtx); return })
	eg.Go(func() (err error) { divisions, err = uc.divisionUC.GetAll(egCtx); return })
	if err := eg.Wait(); err != nil {
		return nil, err
	}

	return &EditFormView{Event: ev, Players: players, Divisions: divisions}, nil
}
