package event

import (
	"context"

	"opentdmni/internal/domain/errs"

	"opentdmni/internal/domain/division"
	eventdomain "opentdmni/internal/domain/event"
	"opentdmni/internal/domain/player"
)

type RecalculateEventEloUseCase struct {
	tournamentRepo eventdomain.Repository
	matchRepo      eventdomain.MatchRepository
	playerRepo     player.Repository
	divisionRepo   division.Repository
}

func NewRecalculateEventEloUseCase(tournamentRepo eventdomain.Repository, matchRepo eventdomain.MatchRepository, playerRepo player.Repository, divisionRepo division.Repository) *RecalculateEventEloUseCase {
	return &RecalculateEventEloUseCase{
		tournamentRepo: tournamentRepo,
		matchRepo:      matchRepo,
		playerRepo:     playerRepo,
		divisionRepo:   divisionRepo,
	}
}

func (uc *RecalculateEventEloUseCase) Execute(ctx context.Context, tournamentID string) error {
	t, err := uc.tournamentRepo.GetByID(ctx, tournamentID)
	if err != nil {
		return err
	}

	if t.SkipElo {
		return errs.Invalid("cannot recalculate Elo: event has skip Elo enabled")
	}

	snapshots, err := uc.tournamentRepo.GetParticipantSnapshots(ctx, tournamentID)
	if err != nil {
		return err
	}

	// Replace this event's previously applied change with the new one
	changes, err := rateEvent(ctx, uc.tournamentRepo, uc.matchRepo, uc.divisionRepo, t, snapshots)
	if err != nil {
		return err
	}
	if err := persistEventElo(ctx, uc.tournamentRepo, uc.playerRepo, t, snapshots, changes); err != nil {
		return err
	}

	// Recalculate metrics
	snapshots, err = uc.tournamentRepo.GetParticipantSnapshots(ctx, tournamentID)
	if err != nil {
		return err
	}
	calculator := eventdomain.NewMetricsCalculator()
	t.Metrics = calculator.Calculate(t, snapshots)

	return uc.tournamentRepo.Update(ctx, t)
}
