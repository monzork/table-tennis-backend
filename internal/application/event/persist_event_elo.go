package event

import (
	"context"
	"fmt"

	tournamentDomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

// persistEventElo applies this event's changes to its players and entries, see
// tournamentDomain.ApplyEventElo.
func persistEventElo(
	ctx context.Context,
	tournamentRepo tournamentDomain.Repository,
	playerRepo player.Repository,
	t *tournamentDomain.Event,
	snapshots []tournamentDomain.ParticipantSnapshot,
	changes map[string]tournamentDomain.EloChange,
) error {
	snapByID := make(map[string]tournamentDomain.ParticipantSnapshot, len(snapshots))
	for _, s := range snapshots {
		snapByID[s.PlayerID] = s
	}
	participant := make(map[string]bool, len(t.Participants))
	var ids []string
	for _, p := range t.Participants {
		participant[p.ID] = true
		ids = append(ids, p.ID)
	}
	for id := range changes {
		if !participant[id] {
			ids = append(ids, id)
		}
	}

	players, err := playerRepo.GetByIDs(ctx, ids)
	if err != nil {
		return fmt.Errorf("loading players to persist final Elo: %w", err)
	}

	var after []*player.Player
	for _, p := range players {
		entry := tournamentDomain.ApplyEventElo(p, t.AgeCategory, snapByID[p.ID], changes[p.ID])
		if participant[p.ID] {
			after = append(after, entry)
		}
	}

	if !t.SkipElo {
		if err := playerRepo.UpdateEloForCategory(ctx, t.AgeCategory, players); err != nil {
			return fmt.Errorf("persisting final Elo: %w", err)
		}
	}
	if err := tournamentRepo.UpdateParticipantsElo(ctx, t.ID, t.AgeCategory, after); err != nil {
		return fmt.Errorf("persisting Elo snapshots: %w", err)
	}
	return nil
}
