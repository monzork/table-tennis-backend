package event

import (
	"context"
	"fmt"
	"log/slog"

	"table-tennis-backend/internal/domain/division"
	tournamentDomain "table-tennis-backend/internal/domain/event"
)

// rateEvent runs the rating domain service and stores the per-match deltas and
// podium record. Both are best effort: a failure there doesn't undo the event.
// The caller persists the returned rating changes.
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
		slog.Warn("failed to persist match Elo deltas", "eventID", t.ID, "error", err)
	}
	if err := tournamentRepo.SavePlacementResults(ctx, t.ID, result.Placements); err != nil {
		slog.Warn("failed to persist placement results", "eventID", t.ID, "error", err)
	}
	return result.Changes, nil
}
