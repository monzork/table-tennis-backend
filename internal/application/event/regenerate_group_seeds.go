package event

import (
	"context"

	"table-tennis-backend/internal/domain/errs"

	"golang.org/x/sync/errgroup"

	eventdomain "table-tennis-backend/internal/domain/event"
)

type RegenerateGroupSeedsUseCase struct {
	tournamentRepo eventdomain.Repository
	matchRepo      eventdomain.MatchRepository
}

func NewRegenerateGroupSeedsUseCase(
	tournamentRepo eventdomain.Repository,
	matchRepo eventdomain.MatchRepository,
) *RegenerateGroupSeedsUseCase {
	return &RegenerateGroupSeedsUseCase{
		tournamentRepo: tournamentRepo,
		matchRepo:      matchRepo,
	}
}

func (uc *RegenerateGroupSeedsUseCase) Execute(ctx context.Context, eventID string) error {
	var (
		t           *eventdomain.Event
		hasActivity bool
	)

	g, gCtx := errgroup.WithContext(ctx)

	g.Go(func() error {
		var err error
		t, err = uc.tournamentRepo.GetByID(gCtx, eventID)
		return err
	})

	g.Go(func() error {
		var err error
		hasActivity, err = uc.matchRepo.HasStartedOrFinishedMatches(gCtx, eventID)
		return err
	})

	if err := g.Wait(); err != nil {
		return err
	}

	if t.Status == eventdomain.StatusFinished {
		return errs.Invalid("cannot regenerate seeds: event is already finished")
	}

	if t.ManualSeedingLocked {
		return errs.Invalid("cannot regenerate seeds: event seeding is locked")
	}

	if hasActivity {
		return errs.Invalid("cannot regenerate seeds: matches have already been started or finished")
	}

	if err := (&eventdomain.OpenBracketSnakeSeeder{}).AssignGroups(t); err != nil {
		return err
	}

	if err := uc.matchRepo.DeleteByEvent(ctx, eventID); err != nil {
		return err
	}

	return uc.tournamentRepo.UpdateGroups(ctx, t)
}
