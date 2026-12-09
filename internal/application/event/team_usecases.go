package event

import (
	"context"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
)

type CreateTeamUseCase struct {
	repo eventdomain.TeamRepository
}

func NewCreateTeamUseCase(repo eventdomain.TeamRepository) *CreateTeamUseCase {
	return &CreateTeamUseCase{repo: repo}
}

func (uc *CreateTeamUseCase) Execute(ctx context.Context, tournamentIDStr string, name string) (*eventdomain.Team, error) {
	team, err := eventdomain.NewTeam(idgen.Generate(), tournamentIDStr, name)
	if err != nil {
		return nil, err
	}

	if err := uc.repo.SaveTeam(ctx, team); err != nil {
		return nil, err
	}

	return team, nil
}

type DeleteTeamUseCase struct {
	repo eventdomain.TeamRepository
}

func NewDeleteTeamUseCase(repo eventdomain.TeamRepository) *DeleteTeamUseCase {
	return &DeleteTeamUseCase{repo: repo}
}

func (uc *DeleteTeamUseCase) Execute(ctx context.Context, idStr string) error {
	return uc.repo.DeleteTeam(ctx, idStr)
}

type AssignPlayerToTeamUseCase struct {
	repo eventdomain.TeamRepository
}

func NewAssignPlayerToTeamUseCase(repo eventdomain.TeamRepository) *AssignPlayerToTeamUseCase {
	return &AssignPlayerToTeamUseCase{repo: repo}
}

func (uc *AssignPlayerToTeamUseCase) Execute(ctx context.Context, teamIDStr string, playerIDStr string) error {
	return uc.repo.AddPlayerToTeam(ctx, teamIDStr, playerIDStr)
}

type RemovePlayerFromTeamUseCase struct {
	repo eventdomain.TeamRepository
}

func NewRemovePlayerFromTeamUseCase(repo eventdomain.TeamRepository) *RemovePlayerFromTeamUseCase {
	return &RemovePlayerFromTeamUseCase{repo: repo}
}

func (uc *RemovePlayerFromTeamUseCase) Execute(ctx context.Context, teamIDStr string, playerIDStr string) error {
	return uc.repo.RemovePlayerFromTeam(ctx, teamIDStr, playerIDStr)
}
