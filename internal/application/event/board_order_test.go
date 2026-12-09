package event_test

import (
	"testing"

	appevent "table-tennis-backend/internal/application/event"
	eventdomain "table-tennis-backend/internal/domain/event"
)

func TestBuildBoardCards_InProgressFollowsTableOrder(t *testing.T) {
	table := func(n int) *int { return &n }
	ev := &eventdomain.Event{ID: "ev", Type: "singles", Format: "elimination", Matches: []eventdomain.Match{
		{ID: "b", Status: "in_progress", Stage: "final", TableNumber: table(4)},
		{ID: "a", Status: "in_progress", Stage: "final", TableNumber: table(1)},
		{ID: "c", Status: "in_progress", Stage: "final"},
	}}
	_, playing, _ := appevent.BuildBoardCards(ev, nil)
	if len(playing) != 3 || playing[0].MatchID != "a" || playing[1].MatchID != "b" || playing[2].MatchID != "c" {
		t.Errorf("expected a, b, c, got %+v", playing)
	}
}
