package tournament

import (
	"context"

	divisionDomain "table-tennis-backend/internal/domain/division"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentDomain "table-tennis-backend/internal/domain/tournament"
)

// DivisionHoldWriter persists players' division holds.
type DivisionHoldWriter interface {
	UpdateDivisionHolds(ctx context.Context, players []*playerDomain.Player) error
}

// WithDivisionHolds makes a concluded tournament also update which division
// each of its open singles players holds.
func (uc *ApplyInactivityDecayUseCase) WithDivisionHolds(divisions divisionDomain.Repository, writer DivisionHoldWriter, settings divisionDomain.HoldSettingsRepository) *ApplyInactivityDecayUseCase {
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

	// Event participants carry the Elo they started the event with.
	before := make(map[string]int16)
	var ids []string
	for _, e := range t.Events {
		if e.SkipElo || e.Type != "singles" || (e.AgeCategory != "" && e.AgeCategory != "open") {
			continue
		}
		for _, p := range e.Participants {
			if elo, ok := before[p.ID]; !ok {
				before[p.ID] = p.SinglesElo
				ids = append(ids, p.ID)
			} else if p.SinglesElo < elo {
				before[p.ID] = p.SinglesElo
			}
		}
	}
	if len(ids) == 0 {
		return nil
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
	gendered := divisionDomain.OnlyGendered(divisions)
	for _, p := range players {
		p.DivisionFloor, p.DivisionProtection = p.NextDivisionHold(before[p.ID], func(elo int16) int16 {
			for _, d := range gendered {
				if d.MatchesGender(p.Gender) && d.ContainsElo(elo) {
					return d.MinElo
				}
			}
			return 0
		}, settings.ProtectionTournaments, settings.RelegationBuffer)
		p.DivisionBuffer = settings.RelegationBuffer
	}
	return uc.holdWriter.UpdateDivisionHolds(ctx, players)
}
