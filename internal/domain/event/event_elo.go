package event

import (
	"math"

	"table-tennis-backend/internal/domain/player"
)

// EloChange is what one event did to one player's ratings.
type EloChange struct{ Singles, Doubles int16 }

// NewEloChange rounds the deltas an event accumulated on its starting ratings.
func NewEloChange(startSingles, startDoubles int16, deltaSingles, deltaDoubles float64) EloChange {
	return EloChange{
		Singles: int16(math.Round(float64(startSingles)+deltaSingles)) - startSingles,
		Doubles: int16(math.Round(float64(startDoubles)+deltaDoubles)) - startDoubles,
	}
}

// ApplyEventElo adds an event's change on top of p's current rating, never
// overwriting it: a player in several events of one tournament keeps every
// result regardless of the order they are finished in. Whatever the snapshot
// shows this event already applied is taken back first, so re-running it does
// not stack.
//
// It returns the player as the event's entry should record them, keeping
// elo_after - elo_before equal to this event's own change.
func ApplyEventElo(p *player.Player, ageCategory string, snap ParticipantSnapshot, change EloChange) *player.Player {
	entry := *p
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
		current := p.EloFor(ageCategory, pool.name) + pool.change - applied
		p.UpdateEloFor(ageCategory, pool.name, current)

		before := current - pool.change
		if pool.before != nil {
			before = *pool.before
		}
		entry.UpdateEloFor(ageCategory, pool.name, before+pool.change)
	}
	return &entry
}
