package tournament

import (
	"context"
	"slices"
	"time"

	"table-tennis-backend/internal/application/event"
	tournamentDomain "table-tennis-backend/internal/domain/tournament"
)

// BoardFilter narrows the cards on a board. The zero value shows them all.
type BoardFilter = event.BoardFilter

// Board is the tournament board ready to show.
type Board struct {
	Tournament                      *tournamentDomain.Tournament
	Scheduled, InProgress, Finished []event.BoardCard
	Tables                          []event.TableVM
	// Divisions and Categories are those present before filtering.
	Divisions, Categories, Stages []string
	// FinishedTotal counts every finished match that passes the filter, of
	// which Finished lists the latest.
	FinishedTotal int
}

// View builds the filtered board of a tournament.
func (uc *GetBoardDataUseCase) View(ctx context.Context, id string, filter BoardFilter) (Board, error) {
	t, _, scheduled, inProgress, finished, err := uc.Execute(ctx, id)
	if err != nil {
		return Board{}, err
	}
	// Tables come from every match in progress: a table is still busy when its
	// match is filtered out of view.
	b := Board{Tournament: t, Tables: event.BuildEventTables(t.TableCount(), inProgress)}
	cards := slices.Concat(scheduled, inProgress, finished)
	b.Divisions = event.DistinctNames(cards, func(c event.BoardCard) string { return c.DivisionName })
	b.Categories = event.DistinctNames(cards, func(c event.BoardCard) string { return c.Category })

	b.Stages = event.DistinctNames(cards, func(c event.BoardCard) string { return c.Stage })
	event.MarkNextUp(scheduled, time.Now())
	finishedHits := filter.Filter(finished)
	b.Scheduled, b.InProgress = filter.Filter(scheduled), filter.Filter(inProgress)
	b.Finished, b.FinishedTotal = filter.Recent(finishedHits), len(finishedHits)
	return b, nil
}
