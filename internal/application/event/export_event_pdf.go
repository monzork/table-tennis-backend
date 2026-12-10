package event

import (
	"context"
	"log/slog"

	"table-tennis-backend/internal/domain/division"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/pdf"

	"golang.org/x/sync/errgroup"
)

type ExportTournamentPdfUseCase struct {
	tournamentRepo eventdomain.Repository
	divisionRepo   division.Repository
	pdfGenerator   pdf.Generator
}

func NewExportTournamentPdfUseCase(tournamentRepo eventdomain.Repository, divisionRepo division.Repository, pdfGenerator pdf.Generator) *ExportTournamentPdfUseCase {
	return &ExportTournamentPdfUseCase{
		tournamentRepo: tournamentRepo,
		divisionRepo:   divisionRepo,
		pdfGenerator:   pdfGenerator,
	}
}

func (uc *ExportTournamentPdfUseCase) Execute(ctx context.Context, tournamentIDStr string, lang string) ([]byte, error) {
	var (
		t         *eventdomain.Event
		divs      []*division.Division
		snapshots []eventdomain.ParticipantSnapshot
	)
	eg, egCtx := errgroup.WithContext(ctx)
	// Divisions only label the report: log and carry on without them.
	eg.Go(func() error {
		var err error
		if divs, err = uc.divisionRepo.GetAll(egCtx); err != nil {
			slog.Warn("event export: loading divisions", "event", tournamentIDStr, "err", err)
		}
		return nil
	})
	eg.Go(func() (err error) {
		snapshots, err = uc.tournamentRepo.GetParticipantSnapshots(egCtx, tournamentIDStr)
		return
	})
	eg.Go(func() (err error) { t, err = uc.tournamentRepo.GetByID(egCtx, tournamentIDStr); return })
	// Missing Elo snapshots would make the report silently wrong, so that
	// failure (and the event itself) aborts the export.
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	t.ParticipantSnapshots = snapshots
	return uc.pdfGenerator.GenerateTournamentReport(t, divs, lang)
}
