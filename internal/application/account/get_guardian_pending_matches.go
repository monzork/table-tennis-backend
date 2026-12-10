package account

import (
	"context"
	"log/slog"
	"sync"

	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	playerApp "table-tennis-backend/internal/application/player"

	"golang.org/x/sync/errgroup"
)

// PlayerPendingMatches pairs a linked player with their pending-match list,
// for the account dashboard's cross-player view.
type PlayerPendingMatches struct {
	Player  *player.Player
	Matches []eventdomain.PlayerPendingMatchDetail
}

// GetGuardianPendingMatchesUseCase composes GetLinkedPlayersUseCase with a
// per-player GetPlayerPendingMatchesUseCase fan-out (parallel via errgroup,
// same pattern as GetPlayerTournamentStatsUseCase) for the account
// dashboard's cross-player pending list.
type GetGuardianPendingMatchesUseCase struct {
	getLinkedPlayersUC  *GetLinkedPlayersUseCase
	getPendingMatchesUC *playerApp.GetPlayerPendingMatchesUseCase
}

func NewGetGuardianPendingMatchesUseCase(getLinkedPlayersUC *GetLinkedPlayersUseCase, getPendingMatchesUC *playerApp.GetPlayerPendingMatchesUseCase) *GetGuardianPendingMatchesUseCase {
	return &GetGuardianPendingMatchesUseCase{getLinkedPlayersUC: getLinkedPlayersUC, getPendingMatchesUC: getPendingMatchesUC}
}

func (uc *GetGuardianPendingMatchesUseCase) Execute(ctx context.Context, accountID string) ([]PlayerPendingMatches, error) {
	players, err := uc.getLinkedPlayersUC.Execute(ctx, accountID)
	if err != nil {
		return nil, err
	}

	results := make([]PlayerPendingMatches, len(players))
	var mu sync.Mutex

	eg, egCtx := errgroup.WithContext(ctx)
	for i, p := range players {
		i, p := i, p
		eg.Go(func() error {
			matches, err := uc.getPendingMatchesUC.Execute(egCtx, p.ID)
			if err != nil {
				// Best-effort by design: one linked player's failure must not
				// hide the others, so log it and skip that player.
				slog.Warn("guardian pending matches: skipping player", "player", p.ID, "err", err)
				return nil
			}
			mu.Lock()
			results[i] = PlayerPendingMatches{Player: p, Matches: matches}
			mu.Unlock()
			return nil
		})
	}
	_ = eg.Wait() // the goroutines above never return an error

	return results, nil
}
