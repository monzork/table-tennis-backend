package event

import (
	"context"

	"table-tennis-backend/internal/domain/errs"

	"table-tennis-backend/internal/domain/division"
	tournamentDomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

type RecalculateTournamentEloUseCase struct {
	tournamentRepo tournamentDomain.Repository
	matchRepo      tournamentDomain.MatchRepository
	playerRepo     player.Repository
	divisionRepo   division.Repository
}

func NewRecalculateTournamentEloUseCase(tournamentRepo tournamentDomain.Repository, matchRepo tournamentDomain.MatchRepository, playerRepo player.Repository, divisionRepo division.Repository) *RecalculateTournamentEloUseCase {
	return &RecalculateTournamentEloUseCase{
		tournamentRepo: tournamentRepo,
		matchRepo:      matchRepo,
		playerRepo:     playerRepo,
		divisionRepo:   divisionRepo,
	}
}

func (uc *RecalculateTournamentEloUseCase) Execute(ctx context.Context, tournamentID string) error {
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
	calculator := tournamentDomain.NewMetricsCalculator()
	t.Metrics = calculator.Calculate(t, snapshots)

	return uc.tournamentRepo.Update(ctx, t)
}
