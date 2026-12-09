package event

import (
	"context"
	eventdomain "table-tennis-backend/internal/domain/event"
)

type GetEventsUseCase struct {
	repo eventdomain.Repository
}

func NewGetEventsUseCase(repo eventdomain.Repository) *GetEventsUseCase {
	return &GetEventsUseCase{repo: repo}
}

func (uc *GetEventsUseCase) Execute(ctx context.Context) ([]*eventdomain.Event, error) {
	return uc.repo.GetAll(ctx)
}
