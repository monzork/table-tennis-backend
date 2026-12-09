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
	Event     *tournamentDomain.Event
	Divisions []*divisionDomain.Division
	// Scheduled lists the first of the queue; ScheduledAll every scheduled match
	// that passes the filter, for the dropdown that seats one on a free table.
	Scheduled, ScheduledAll []BoardCard
	InProgress              []BoardCard
	Finished                []BoardCard
	AllDivs                 []string
	AllStages               []string
	// Running is every match in progress, whatever the filter, as tables show them all.
	Running []BoardCard
	// ScheduledTotal and FinishedTotal count every match that passes the filter,
	// of which Scheduled lists the first and Finished the latest.
	ScheduledTotal, FinishedTotal int
}

// builtBoard is an event's board before any filter. It is shared between
// screens, so nothing may change it.
type builtBoard struct {
	event                           *tournamentDomain.Event
	divisions                       []*divisionDomain.Division
	scheduled, inProgress, finished []BoardCard
}

type GetBoardViewUseCase struct {
	getByID    *GetTournamentByIDUseCase
	divisionUC *division.DivisionUseCase
	cache      *BoardCache[*builtBoard]
}

func NewGetBoardViewUseCase(getByID *GetTournamentByIDUseCase, divisionUC *division.DivisionUseCase) *GetBoardViewUseCase {
	return &GetBoardViewUseCase{
		getByID:    getByID,
		divisionUC: divisionUC,
		cache:      NewBoardCache[*builtBoard](),
	}
}

// build loads the event and the divisions together and turns them into cards.
func (uc *GetBoardViewUseCase) build(ctx context.Context, id string) (*builtBoard, error) {
	var (
		wg        sync.WaitGroup
		ev        *tournamentDomain.Event
		err       error
		divisions []*divisionDomain.Division
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		ev, err = uc.getByID.Execute(ctx, id)
	}()
	go func() {
		defer wg.Done()
		divisions, _ = uc.divisionUC.GetAll(ctx)
	}()
	wg.Wait()
	if err != nil {
		return nil, err
	}
	scheduled, inProgress, finished := BuildBoardCards(ev, divisions)
	return &builtBoard{event: ev, divisions: divisions, scheduled: scheduled, inProgress: inProgress, finished: finished}, nil
}

func (uc *GetBoardViewUseCase) Execute(ctx context.Context, id string, f BoardFilter) (*BoardView, error) {
	// One build serves every screen; it is read-only from here on, except for
	// the queue, which gets its own copy to mark the next match on.
	b, err := uc.cache.Get(id, func() (*builtBoard, error) { return uc.build(context.WithoutCancel(ctx), id) })
	if err != nil {
		return nil, err
	}
	scheduled := slices.Clone(b.scheduled)
	MarkNextUp(scheduled, time.Now())

	all := slices.Concat(scheduled, b.inProgress, b.finished)
	scheduledHits, finishedHits := f.Filter(scheduled), f.Filter(b.finished)
	return &BoardView{
		Event:          b.event,
		Divisions:      b.divisions,
		Scheduled:      f.Upcoming(scheduledHits),
		ScheduledAll:   scheduledHits,
		InProgress:     f.Filter(b.inProgress),
		Finished:       f.Recent(finishedHits),
		Running:        b.inProgress,
		AllDivs:        DistinctNames(all, func(c BoardCard) string { return c.DivisionName }),
		AllStages:      DistinctNames(all, func(c BoardCard) string { return c.Stage }),
		ScheduledTotal: len(scheduledHits),
		FinishedTotal:  len(finishedHits),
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
