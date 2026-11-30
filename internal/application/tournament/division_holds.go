package tournament

import (
	"context"

	divisionDomain "table-tennis-backend/internal/domain/division"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentDomain "table-tennis-backend/internal/domain/tournament"
)

// WithDivisionHolds makes a concluded tournament also update which division
// each of its open singles players holds.
func (uc *ApplyInactivityDecayUseCase) WithDivisionHolds(divisions divisionDomain.Repository, writer playerDomain.HoldWriter, settings divisionDomain.HoldSettingsRepository) *ApplyInactivityDecayUseCase {
	uc.divisionRepo, uc.holdWriter, uc.holdSettings = divisions, writer, settings
	return uc
}

// updateDivisionHolds counts t as one tournament for everyone who played open
// singles in it.
//
// ponytail: not idempotent; adding an event to a concluded tournament and
// finishing it would count the tournament twice.
func (uc *ApplyInactivityDecayUseCase) updateDivisionHolds(ctx context.Context, t *tournamentDomain.Tournament) error {
	if uc.holdWriter == nil {
		return nil
	}

	before := t.OpenSinglesStartingElo()
	if len(before) == 0 {
		return nil
	}
	ids := make([]string, 0, len(before))
	for id := range before {
		ids = append(ids, id)
	}

	divisions, err := uc.divisionRepo.GetAll(ctx)
	if err != nil {
		return err
	}
	settings, err := uc.holdSettings.GetHoldSettings(ctx)
	if err != nil {
		return err
	}
	players, err := uc.playerRepo.GetByIDs(ctx, ids)
	if err != nil {
		return err
	}
	for _, p := range players {
		p.DivisionFloor, p.DivisionProtection = p.NextDivisionHold(before[p.ID], func(elo int16) int16 {
			return divisionDomain.BandMin(divisions, p.Gender, elo)
		}, settings.ProtectionTournaments, settings.RelegationBuffer)
		p.DivisionBuffer = settings.RelegationBuffer
	}
	return uc.holdWriter.UpdateDivisionHolds(ctx, players)
}
