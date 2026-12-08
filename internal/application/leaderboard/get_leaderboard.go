package leaderboard

import (
	"context"
	"table-tennis-backend/internal/domain/player"
)

type GetLeaderboardUseCase struct {
	playerRepo player.Repository
}

func NewGetLeaderboardUseCase(repo player.Repository) *GetLeaderboardUseCase {
	return &GetLeaderboardUseCase{playerRepo: repo}
}

// Returns players ordered by Elo descending based on type
func (uc *GetLeaderboardUseCase) Execute(ctx context.Context, rankingType string) ([]*player.Player, error) {
	if rankingType == "doubles" {
		return uc.playerRepo.GetAllDoubles(ctx)
	}
	return uc.playerRepo.GetAllSingles(ctx)
}

// For backward compatibility with Admin list
func (uc *GetLeaderboardUseCase) ExecuteSingles(ctx context.Context) ([]*player.Player, error) {
	return uc.playerRepo.GetAllSingles(ctx)
}

// Players looks up just the named players, for pages that show a few of them.
func (uc *GetLeaderboardUseCase) Players(ctx context.Context, ids []string) ([]*player.Player, error) {
	return uc.playerRepo.GetByIDs(ctx, ids)
}
