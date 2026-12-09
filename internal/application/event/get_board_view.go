package event

import (
	"context"
	"slices"
	"sync"
	"time"

	"table-tennis-backend/internal/application/division"
	divisionDomain "table-tennis-backend/internal/domain/division"
	tournamentDomain "table-tennis-backend/internal/domain/event"
)

type BoardView struct {
	Event      *tournamentDomain.Event
	Divisions  []*divisionDomain.Division
	Scheduled  []BoardCard
	InProgress []BoardCard
	Finished   []BoardCard
	AllDivs    []string
	AllStages  []string
	// Running is every match in progress, whatever the filter, as tables show them all.
	Running []BoardCard
	// FinishedTotal counts every finished match that passes the filter, of
	// which Finished lists the latest.
	FinishedTotal int
}

type GetBoardViewUseCase struct {
	getByID    *GetTournamentByIDUseCase
	divisionUC *division.DivisionUseCase
}

func NewGetBoardViewUseCase(getByID *GetTournamentByIDUseCase, divisionUC *division.DivisionUseCase) *GetBoardViewUseCase {
	return &GetBoardViewUseCase{
		getByID:    getByID,
		divisionUC: divisionUC,
	}
}

func (uc *GetBoardViewUseCase) Execute(ctx context.Context, id string, f BoardFilter) (*BoardView, error) {
	type result struct {
		event     *tournamentDomain.Event
		err       error
		divisions []*divisionDomain.Division
	}
	var res result
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		res.event, res.err = uc.getByID.Execute(ctx, id)
	}()
	go func() {
		defer wg.Done()
		res.divisions, _ = uc.divisionUC.GetAll(ctx)
	}()
	wg.Wait()

	if res.err != nil {
		return nil, res.err
	}

	scheduled, inProgress, finished := BuildBoardCards(res.event, res.divisions)
	allDivs := DistinctNames(slices.Concat(scheduled, inProgress, finished), func(c BoardCard) string { return c.DivisionName })

	MarkNextUp(scheduled, time.Now())
	finishedHits := f.Filter(finished)
	return &BoardView{
		Event:         res.event,
		Divisions:     res.divisions,
		Scheduled:     f.Filter(scheduled),
		InProgress:    f.Filter(inProgress),
		Finished:      f.Recent(finishedHits),
		Running:       inProgress,
		AllDivs:       allDivs,
		AllStages:     DistinctNames(slices.Concat(scheduled, inProgress, finished), func(c BoardCard) string { return c.Stage }),
		FinishedTotal: len(finishedHits),
	}, nil
}

// DistinctNames lists, sorted and once each, the non-empty names on the cards.
func DistinctNames(cards []BoardCard, name func(BoardCard) string) []string {
	var out []string
	for _, c := range cards {
		if n := name(c); n != "" {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
