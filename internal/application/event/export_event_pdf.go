package event

import (
	"context"
	"sync"

	"table-tennis-backend/internal/domain/division"
	tournamentDomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/pdf"
)

type ExportTournamentPdfUseCase struct {
	tournamentRepo tournamentDomain.Repository
	divisionRepo   division.Repository
	pdfGenerator   pdf.Generator
}

func NewExportTournamentPdfUseCase(tournamentRepo tournamentDomain.Repository, divisionRepo division.Repository, pdfGenerator pdf.Generator) *ExportTournamentPdfUseCase {
	return &ExportTournamentPdfUseCase{
		tournamentRepo: tournamentRepo,
		divisionRepo:   divisionRepo,
		pdfGenerator:   pdfGenerator,
	}
}

func (uc *ExportTournamentPdfUseCase) Execute(ctx context.Context, tournamentIDStr string, lang string) ([]byte, error) {
	// Divisions and snapshots are best-effort and need nothing from the event.
	var wg sync.WaitGroup
	var divs []*division.Division
	var snapshots []tournamentDomain.ParticipantSnapshot
	wg.Go(func() { divs, _ = uc.divisionRepo.GetAll(ctx) })
	wg.Go(func() { snapshots, _ = uc.tournamentRepo.GetParticipantSnapshots(ctx, tournamentIDStr) })
	t, err := uc.tournamentRepo.GetByID(ctx, tournamentIDStr)
	wg.Wait()
	if err != nil {
		return nil, err
	}
	t.ParticipantSnapshots = snapshots
	return uc.pdfGenerator.GenerateTournamentReport(t, divs, lang)
}
