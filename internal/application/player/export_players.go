package player

import (
	"context"

	domain "table-tennis-backend/internal/domain/player"
)

// ExportPlayersUseCase produces the player list document.
type ExportPlayersUseCase struct {
	repo     domain.Repository
	exporter domain.RosterExporter
}

func NewExportPlayersUseCase(repo domain.Repository, exporter domain.RosterExporter) *ExportPlayersUseCase {
	return &ExportPlayersUseCase{repo: repo, exporter: exporter}
}

func (uc *ExportPlayersUseCase) Execute(ctx context.Context) ([]byte, error) {
	players, err := uc.repo.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	return uc.exporter.Export(domain.Rosters(players))
}
