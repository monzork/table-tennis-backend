package match_test

import (
	"context"
	"testing"

	"table-tennis-backend/internal/application/match"
	eventDomain "table-tennis-backend/internal/domain/event"
)

func TestTableTaken(t *testing.T) {
	parent := "t1"
	matches, events := newMockMatchRepo(), newMockEventRepo()
	events.events["alone"] = &eventDomain.Event{ID: "alone"}
	events.events["child"] = &eventDomain.Event{ID: "child", TournamentID: &parent}
	matches.occupiedTables[2] = true
	uc := match.NewUpdateMatchScoreUseCase(matches, events)

	for _, tc := range []struct {
		event string
		table int
		want  bool
	}{{"alone", 2, true}, {"child", 2, true}, {"child", 3, false}, {"missing", 2, false}} {
		if got := uc.TableTaken(context.Background(), tc.event, "m1", tc.table); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
	if match.OccupiedTables(context.Background(), matches, nil) != nil {
		t.Error("no event means no occupied tables")
	}
}
