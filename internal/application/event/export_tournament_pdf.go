package event

import (
	"context"
	"fmt"

	divisionDomain "table-tennis-backend/internal/domain/division"
	subEventDomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/pdf"
	playerDomain "table-tennis-backend/internal/domain/player"
	eventDomain "table-tennis-backend/internal/domain/tournament"

	"golang.org/x/sync/errgroup"
)

type ExportEventPdfUseCase struct {
	eventRepo    eventDomain.Repository
	subEventRepo subEventDomain.ParticipantRepository
	divisionRepo divisionDomain.Repository
	pdfGenerator pdf.Generator
	idAccessLog  playerDomain.IDAccessLog
}

// WithIDAccessLog records every player whose ID photos go into a report.
func (uc *ExportEventPdfUseCase) WithIDAccessLog(l playerDomain.IDAccessLog) *ExportEventPdfUseCase {
	uc.idAccessLog = l
	return uc
}

func NewExportEventPdfUseCase(eventRepo eventDomain.Repository, subEventRepo subEventDomain.ParticipantRepository, divisionRepo divisionDomain.Repository, pdfGenerator pdf.Generator) *ExportEventPdfUseCase {
	return &ExportEventPdfUseCase{
		eventRepo:    eventRepo,
		subEventRepo: subEventRepo,
		divisionRepo: divisionRepo,
		pdfGenerator: pdfGenerator,
	}
}

func (uc *ExportEventPdfUseCase) Execute(ctx context.Context, eventID string, lang string) ([]byte, error) {
	e, err := uc.eventRepo.GetByIDDeep(ctx, eventID)
	if err != nil {
		return nil, err
	}
	divs, err := uc.divisionRepo.GetAll(ctx)
	if err != nil {
		return nil, err
	}

	// Fetch each child event's participant Elo snapshots concurrently, since
	// they're independent per-event reads.
	eg, egCtx := errgroup.WithContext(ctx)
	for _, childEvent := range e.Events {
		eg.Go(func() error {
			childEvent.ParticipantSnapshots, _ = uc.subEventRepo.GetParticipantSnapshots(egCtx, childEvent.ID)
			return nil
		})
	}
	_ = eg.Wait()

	// Logged before generating: no log entry, no document.
	if e.IncludeIDPhotosInReport && uc.idAccessLog != nil {
		var entries []playerDomain.IDAccess
		seen := map[string]bool{}
		for _, childEvent := range e.Events {
			for _, p := range childEvent.Participants {
				if p == nil || seen[p.ID] || (p.IDFrontPath == "" && p.IDBackPath == "") {
					continue
				}
				seen[p.ID] = true
				entries = append(entries, playerDomain.IDAccess{AdminUsername: playerDomain.Actor(ctx), PlayerID: p.ID, Action: playerDomain.IDAccessExport, TournamentID: eventID})
			}
		}
		if err := uc.idAccessLog.Record(ctx, entries); err != nil {
			return nil, fmt.Errorf("record ID photo export: %w", err)
		}
	}

	return uc.pdfGenerator.GenerateEventReport(e, divs, e.IncludeIDPhotosInReport, lang)
}
