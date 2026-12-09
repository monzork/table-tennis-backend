package event

import (
	"context"
	eventdomain "table-tennis-backend/internal/domain/event"
)

type MovePlayerUseCase struct {
	repo eventdomain.Repository
}

func NewMovePlayerUseCase(repo eventdomain.Repository) *MovePlayerUseCase {
	return &MovePlayerUseCase{repo: repo}
}

func (uc *MovePlayerUseCase) Execute(ctx context.Context, tournamentIDStr, playerIDStr, targetGroupIDStr string, targetIndex int) error {
	t, err := uc.repo.GetByID(ctx, tournamentIDStr)
	if err != nil {
		return err
	}

	if err := t.MovePlayer(playerIDStr, targetGroupIDStr, targetIndex); err != nil {
		return err
	}

	return uc.repo.UpdateGroups(ctx, t)
}

// Unassign removes one player from their group without touching the others.
func (uc *MovePlayerUseCase) Unassign(ctx context.Context, eventID, playerID string) error {
	t, err := uc.repo.GetByID(ctx, eventID)
	if err != nil {
		return err
	}
	if err := t.UnassignPlayer(playerID); err != nil {
		return err
	}
	return uc.repo.UpdateGroups(ctx, t)
}
