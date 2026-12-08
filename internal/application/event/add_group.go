package event

import (
	"context"
	"fmt"

	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/player"
)

type AddGroupUseCase struct {
	repo event.Repository
}

func NewAddGroupUseCase(repo event.Repository) *AddGroupUseCase {
	return &AddGroupUseCase{repo: repo}
}

func (uc *AddGroupUseCase) Execute(ctx context.Context, eventID string, divisionName string) error {
	t, err := uc.repo.GetByID(ctx, eventID)
	if err != nil {
		return err
	}

	if t.Status == event.StatusFinished {
		return errs.Invalid("cannot add groups to a finished event")
	}

	// Calculate the next group letter
	count := 0
	prefix := divisionName + " - Group "
	for _, g := range t.Groups {
		if len(g.Name) > len(prefix) && g.Name[:len(prefix)] == prefix {
			count++
		}
	}

	newLetter := 'A' + count
	newName := fmt.Sprintf("%s - Group %c", divisionName, newLetter)

	newGroup := event.Group{
		ID:      idgen.Generate(),
		EventID: t.ID,
		Name:    newName,
		Players: []*player.Player{},
	}
	t.Groups = append(t.Groups, newGroup)

	return uc.repo.UpdateGroups(ctx, t)
}
