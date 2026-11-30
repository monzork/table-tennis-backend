package event

import (
	"context"
	"fmt"
	"math"

	tournamentDomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

// eloChange is what one event did to one player's ratings.
type eloChange struct{ Singles, Doubles int16 }

func newEloChange(startSingles, startDoubles int16, deltaSingles, deltaDoubles float64) eloChange {
	return eloChange{
		Singles: int16(math.Round(float64(startSingles)+deltaSingles)) - startSingles,
		Doubles: int16(math.Round(float64(startDoubles)+deltaDoubles)) - startDoubles,
	}
}

// persistEventElo adds this event's changes on top of each player's current
// rating, never overwriting it: a player in several events of one tournament
// keeps every event's result regardless of the order they are finished in.
//
// Each participant snapshot keeps elo_after - elo_before == this event's own
// change, which is what a later recalculation takes back before re-applying.
func persistEventElo(
	ctx context.Context,
	tournamentRepo tournamentDomain.Repository,
	playerRepo player.Repository,
	t *tournamentDomain.Event,
	snapshots []tournamentDomain.ParticipantSnapshot,
	changes map[string]eloChange,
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
		snap, change := snapByID[p.ID], changes[p.ID]
		snapshot := *p
		for _, pool := range []struct {
			name          string
			change        int16
			before, after *int16
		}{
			{"singles", change.Singles, snap.EloBeforeSingles, snap.EloAfterSingles},
			{"doubles", change.Doubles, snap.EloBeforeDoubles, snap.EloAfterDoubles},
		} {
			var applied int16
			if pool.before != nil && pool.after != nil {
				applied = *pool.after - *pool.before
			}
			current := p.EloFor(t.AgeCategory, pool.name) + pool.change - applied
			p.UpdateEloFor(t.AgeCategory, pool.name, current)

			before := current - pool.change
			if pool.before != nil {
				before = *pool.before
			}
			snapshot.UpdateEloFor(t.AgeCategory, pool.name, before+pool.change)
		}
		if participant[p.ID] {
			after = append(after, &snapshot)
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
