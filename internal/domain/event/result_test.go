package event_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"table-tennis-backend/internal/domain/event"
)

// recorder is a ResultStore that notes what it was asked to do.
type recorder struct {
	rubbers []event.Rubber
	tie     *event.MatchLinks
	log     []string
	failAt  int // 1-based call that fails
	calls   int
}

func (r *recorder) note(format string, args ...any) error {
	r.calls++
	if r.calls == r.failAt {
		return errors.New("storage failed")
	}
	r.log = append(r.log, fmt.Sprintf(format, args...))
	return nil
}

func (r *recorder) SaveOutcome(_ context.Context, id string, o event.Outcome) error {
	return r.note("save %s %s %s", id, o.Status, o.Winner)
}
func (r *recorder) SeatWinner(_ context.Context, id, slot, player, partner string) error {
	if partner != "" {
		player += "+" + partner
	}
	return r.note("seat %s in %s %s", player, id, slot)
}
func (r *recorder) ReleaseSeat(_ context.Context, id, slot string, players ...string) error {
	return r.note("release %s %s", id, slot)
}
func (r *recorder) Rubbers(context.Context, string) ([]event.Rubber, error) {
	return slices.Clone(r.rubbers), r.note("rubbers")
}
func (r *recorder) TeamMatch(context.Context, string) (*event.MatchLinks, error) {
	return r.tie, r.note("tie")
}
func (r *recorder) StandDownRubbers(_ context.Context, tie, except string) error {
	return r.note("stand down %s except %s", tie, except)
}

func TestStageRuleOutcome(t *testing.T) {
	rule := event.StageRule{BestOf: 3, PointsToWin: 11, PointsMargin: 2}
	win, loss := event.MatchSet{ScoreA: 11, ScoreB: 5}, event.MatchSet{ScoreA: 5, ScoreB: 11}
	for want, sets := range map[event.Outcome][]event.MatchSet{
		{Status: "finished", Winner: "A"}: {win, win},
		{Status: "finished", Winner: "B"}: {loss, win, loss},
		{Status: "in_progress"}:           {win},
	} {
		if got := rule.Outcome(sets); got != want {
			t.Errorf("%v: got %v want %v", sets, got, want)
		}
	}
}

func TestRecordResult(t *testing.T) {
	won := func(side string) event.Outcome { return event.Outcome{Status: "finished", Winner: side} }
	run := func(store *recorder, match event.MatchLinks, o event.Outcome) []string {
		if err := event.RecordResult(context.Background(), store, match, o); err != nil {
			t.Fatal(err)
		}
		return store.log
	}
	check := func(name string, got []string, want ...string) {
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, want)
		}
	}
	knockout := event.MatchLinks{ID: "m", SideA: "ana", SideB: "bea", NextMatchID: "final", NextSlot: "B"}
	check("winner advances", run(&recorder{}, knockout, won("B")), "save m finished B", "seat bea in final B")
	check("unfinished stays", run(&recorder{}, knockout, event.Outcome{Status: "in_progress"}), "save m in_progress ", "release final B")

	rubber := event.MatchLinks{ID: "r3", SideA: "ana", SideB: "bea", TeamMatchID: "tie"}
	tie := &event.MatchLinks{ID: "tie", SideA: "reds", SideB: "blues", NextMatchID: "final", NextSlot: "A"}
	store := &recorder{tie: tie, rubbers: []event.Rubber{{ID: "r1", Outcome: won("A")}, {ID: "r2", Outcome: won("A")}, {ID: "r3"}}}
	check("third rubber decides the tie", run(store, rubber, won("A")),
		"save r3 finished A", "rubbers", "tie", "save tie finished A", "stand down tie except r3", "seat reds in final A")

	store = &recorder{tie: tie, rubbers: []event.Rubber{{ID: "r1", Outcome: won("A")}, {ID: "r3"}}}
	check("tie still open", run(store, rubber, won("B")), "save r3 finished B", "rubbers", "tie", "save tie in_progress ", "release final A")
	check("tie gone", run(&recorder{}, rubber, won("A")), "save r3 finished A", "rubbers", "tie")

	doubles := event.MatchLinks{ID: "d", SideA: "ana", PartnerA: "carla", SideB: "bea", PartnerB: "dora", NextMatchID: "final", NextSlot: "A"}
	check("both pair members advance", run(&recorder{}, doubles, won("B")), "save d finished B", "seat bea+dora in final A")
	check("a decided match that is undone releases its seat", run(&recorder{}, knockout, event.Outcome{Status: "in_progress"}), "save m in_progress ", "release final B")

	// Any failure stops the rest, so the transaction can be rolled back.
	rubber.NextMatchID = "x"
	for failAt := 1; failAt <= 7; failAt++ {
		store := &recorder{failAt: failAt, tie: tie, rubbers: []event.Rubber{{ID: "r1", Outcome: won("A")}, {ID: "r2", Outcome: won("A")}, {ID: "r3"}}}
		if err := event.RecordResult(context.Background(), store, rubber, won("A")); err == nil || store.calls != failAt {
			t.Errorf("failure at call %d: err=%v after %d calls", failAt, err, store.calls)
		}
	}
}

func TestRubberType(t *testing.T) {
	for format, doubles := range map[string]int{"": 1, "olympic": 1, "corbillon": 3} {
		for order := 1; order <= event.RubbersPerTie; order++ {
			want := "singles"
			if order == doubles {
				want = "doubles"
			}
			if got := event.RubberType(format, order); got != want {
				t.Errorf("%q rubber %d: %s", format, order, got)
			}
		}
	}
}

func TestStageRuleOutcomeEdgeCases(t *testing.T) {
	rule := event.StageRule{BestOf: 5, PointsToWin: 11, PointsMargin: 2}
	set := func(a, b int) event.MatchSet { return event.MatchSet{ScoreA: a, ScoreB: b} }
	for name, tc := range map[string]struct {
		sets []event.MatchSet
		want event.Outcome
	}{
		"deuce needs a two point lead": {[]event.MatchSet{set(11, 10), set(11, 10), set(11, 10)}, event.Outcome{Status: "in_progress"}},
		"long deuce is won":            {[]event.MatchSet{set(12, 10), set(15, 13), set(11, 9)}, event.Outcome{Status: "finished", Winner: "A"}},
		"below the points to win":      {[]event.MatchSet{set(9, 7), set(9, 7), set(9, 7)}, event.Outcome{Status: "in_progress"}},
		"no sets":                      {nil, event.Outcome{Status: "in_progress"}},
		"a drawn set counts for none":  {[]event.MatchSet{set(12, 12), set(12, 12), set(12, 12)}, event.Outcome{Status: "in_progress"}},
		"comeback from 0-2":            {[]event.MatchSet{set(3, 11), set(4, 11), set(11, 5), set(11, 6), set(11, 9)}, event.Outcome{Status: "finished", Winner: "A"}},
	} {
		if got := rule.Outcome(tc.sets); got != tc.want {
			t.Errorf("%s: got %v want %v", name, got, tc.want)
		}
	}
}

func TestRubberWins(t *testing.T) {
	fin := func(w string) event.Rubber {
		return event.Rubber{Outcome: event.Outcome{Status: "finished", Winner: w}}
	}
	running := event.Rubber{Outcome: event.Outcome{Status: "in_progress", Winner: "A"}} // a stale winner must not count
	for name, tc := range map[string]struct {
		rubbers []event.Rubber
		a, b    int
	}{
		"none played":           {nil, 0, 0},
		"unfinished is ignored": {[]event.Rubber{running, fin("B")}, 0, 1},
		"3-2":                   {[]event.Rubber{fin("A"), fin("B"), fin("A"), fin("B"), fin("A")}, 3, 2},
		"finished with no winner (double forfeit) counts for no one": {[]event.Rubber{fin(""), fin("A")}, 1, 0},
	} {
		if a, b := event.RubberWins(tc.rubbers); a != tc.a || b != tc.b {
			t.Errorf("%s: got %d-%d want %d-%d", name, a, b, tc.a, tc.b)
		}
	}
}

func TestTieOutcomeDeadRubbers(t *testing.T) {
	r := func(s event.Status, w string) event.Rubber {
		return event.Rubber{Outcome: event.Outcome{Status: s, Winner: w}}
	}
	dead := r(event.StatusDoubleForfeit, "")
	cases := []struct {
		name    string
		rubbers []event.Rubber
		want    event.Outcome
	}{
		{"open rubber keeps it going", []event.Rubber{r(event.StatusFinished, "A"), r(event.StatusFinished, "A"), r(event.StatusScheduled, ""), dead, dead}, event.Outcome{Status: event.StatusInProgress}},
		{"majority wins", []event.Rubber{r(event.StatusFinished, "B"), r(event.StatusFinished, "B"), r(event.StatusFinished, "B"), r(event.StatusScheduled, ""), r(event.StatusScheduled, "")}, event.Outcome{Status: event.StatusFinished, Winner: "B"}},
		{"all settled, leader wins", []event.Rubber{r(event.StatusFinished, "A"), r(event.StatusFinished, "A"), r(event.StatusFinished, "B"), dead, dead}, event.Outcome{Status: event.StatusFinished, Winner: "A"}},
		{"all settled, even split stays open", []event.Rubber{r(event.StatusFinished, "A"), r(event.StatusFinished, "A"), r(event.StatusFinished, "B"), r(event.StatusFinished, "B"), dead}, event.Outcome{Status: event.StatusInProgress}},
	}
	for _, c := range cases {
		if got := event.TieOutcome(c.rubbers); got != c.want {
			t.Errorf("%s: got %+v want %+v", c.name, got, c.want)
		}
	}
}
