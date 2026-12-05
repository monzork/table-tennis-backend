package match

import (
	"context"
	"log/slog"
	"slices"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

// refereeOptions is who can be picked to referee a match of t: the officials of
// its tournament, who are shared by all of its events, followed by the event's
// own players. Officials are a convenience here, so failing to load them is
// logged and the players are still offered.
func refereeOptions(ctx context.Context, tournamentRepo event.Repository, playerRepo player.Repository, t *event.Event) []*player.Player {
	officials, err := tournamentRepo.GetOfficials(ctx, t.ID)
	if err != nil {
		slog.Warn("failed to load officials", "eventID", t.ID, "error", err)
		return t.Participants
	}
	var outsiders []string
	for _, o := range officials {
		if !slices.ContainsFunc(t.Participants, func(p *player.Player) bool { return p.ID == o.PlayerID }) {
			outsiders = append(outsiders, o.PlayerID)
		}
	}
	if len(outsiders) == 0 {
		return t.Participants
	}
	added, err := playerRepo.GetByIDs(ctx, outsiders)
	if err != nil {
		slog.Warn("failed to load official players", "eventID", t.ID, "error", err)
		return t.Participants
	}
	return append(added, t.Participants...)
}
