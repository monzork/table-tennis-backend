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
	Tournament *tournamentDomain.Tournament
	// Scheduled lists the first of the queue; ScheduledAll every scheduled match
	// that passes the filter, for the dropdown that seats one on a free table.
	Scheduled, ScheduledAll, InProgress, Finished []event.BoardCard
	Tables                                        []event.TableVM
	// Divisions and Categories are those present before filtering.
	Divisions, Categories, Stages []string
	// ScheduledTotal and FinishedTotal count every match that passes the filter,
	// of which Scheduled lists the first and Finished the latest.
	ScheduledTotal, FinishedTotal int
}

// builtBoard is a tournament's board before any filter. It is shared between
// screens, so nothing may change it.
type builtBoard struct {
	tournament                      *tournamentDomain.Tournament
	scheduled, inProgress, finished []event.BoardCard
}

// View builds the filtered board of a tournament.
func (uc *GetBoardDataUseCase) View(ctx context.Context, id string, filter BoardFilter) (Board, error) {
	b, err := uc.cache.Get(id, func() (*builtBoard, error) {
		t, _, scheduled, inProgress, finished, err := uc.Execute(context.WithoutCancel(ctx), id)
		if err != nil {
			return nil, err
		}
		return &builtBoard{tournament: t, scheduled: scheduled, inProgress: inProgress, finished: finished}, nil
	})
	if err != nil {
		return Board{}, err
	}
	// The queue gets its own copy to mark the next match on.
	scheduled := slices.Clone(b.scheduled)
	event.MarkNextUp(scheduled, time.Now())

	// Tables come from every match in progress: a table is still busy when its
	// match is filtered out of view.
	out := Board{Tournament: b.tournament, Tables: event.BuildEventTables(b.tournament.TableCount(), b.inProgress)}
	cards := slices.Concat(scheduled, b.inProgress, b.finished)
	out.Divisions = event.DistinctNames(cards, func(c event.BoardCard) string { return c.DivisionName })
	out.Categories = event.DistinctNames(cards, func(c event.BoardCard) string { return c.Category })
	out.Stages = event.DistinctNames(cards, func(c event.BoardCard) string { return c.Stage })

	scheduledHits, finishedHits := filter.Filter(scheduled), filter.Filter(b.finished)
	out.Scheduled, out.ScheduledAll, out.ScheduledTotal = filter.Upcoming(scheduledHits), scheduledHits, len(scheduledHits)
	out.InProgress = filter.Filter(b.inProgress)
	out.Finished, out.FinishedTotal = filter.Recent(finishedHits), len(finishedHits)
	return out, nil
}
