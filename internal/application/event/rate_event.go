package event

import (
	"context"
	"fmt"

	"table-tennis-backend/internal/domain/division"
	tournamentDomain "table-tennis-backend/internal/domain/event"
)

// rateEvent runs the rating domain service and stores the per-match deltas and
// podium record. The caller persists the returned rating changes, so a failure
// here stops it before any rating is touched and the admin can simply retry.
func rateEvent(
	ctx context.Context,
	tournamentRepo tournamentDomain.Repository,
	matchRepo tournamentDomain.MatchRepository,
	divisionRepo division.Repository,
	t *tournamentDomain.Event,
	snapshots []tournamentDomain.ParticipantSnapshot,
) (map[string]tournamentDomain.EloChange, error) {
	divisions, err := divisionRepo.GetAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("load divisions: %w", err)
	}
	result := tournamentDomain.RatePeriod(t, snapshots, divisions)

	if err := matchRepo.UpdateEloDeltas(ctx, result.MatchDeltas); err != nil {
		return nil, fmt.Errorf("save match Elo deltas: %w", err)
	}
	if err := tournamentRepo.SavePlacementResults(ctx, t.ID, result.Placements); err != nil {
		return nil, fmt.Errorf("save placement results: %w", err)
	}
	return result.Changes, nil
}
