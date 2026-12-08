package tournament

import (
	"context"
	"slices"
	"strings"

	"table-tennis-backend/internal/application/event"
	tournamentDomain "table-tennis-backend/internal/domain/tournament"
)

// BoardFilter narrows the cards on a board. The zero value shows them all.
type BoardFilter struct {
	Query                 string
	Divisions, Categories []string
}

// Board is the tournament board ready to show.
type Board struct {
	Tournament                      *tournamentDomain.Tournament
	Scheduled, InProgress, Finished []event.BoardCard
	Tables                          []event.TableVM
	// Divisions and Categories are those present before filtering.
	Divisions, Categories []string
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

	q := strings.ToLower(filter.Query)
	show := func(cards []event.BoardCard) []event.BoardCard {
		return event.FilterEventBoardCards(cards, q, filter.Divisions, filter.Categories)
	}
	b.Scheduled, b.InProgress, b.Finished = show(scheduled), show(inProgress), show(finished)
	return b, nil
}
