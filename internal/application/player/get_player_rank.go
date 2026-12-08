package player

import (
	"context"
	"table-tennis-backend/internal/domain/player"
)

// GetPlayerRankUseCase reports a player's position within the overall
// (singles or doubles) Elo ranking, e.g. "#12 of 156".
type GetPlayerRankUseCase struct {
	repo player.Repository
}

func NewGetPlayerRankUseCase(repo player.Repository) *GetPlayerRankUseCase {
	return &GetPlayerRankUseCase{repo: repo}
}

// Execute returns rank (1-based position, 0 if the player isn't found or is
// inactive) and the total number of ranked players for rankType ("singles"
// or "doubles"). Inactive players are excluded from both, mirroring the default
// view of the main ranking table.
func (uc *GetPlayerRankUseCase) Execute(ctx context.Context, playerID, rankType string) (rank int, total int, err error) {
	return uc.repo.Standing(ctx, playerID, rankType)
}
