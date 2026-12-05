package event_test

import (
	"strings"
	"testing"

	"table-tennis-backend/internal/domain/event"
)

func TestEvent_MatchesInProgress_OrdersByTable(t *testing.T) {
	table := func(n int) *int { return &n }
	e := &event.Event{Matches: []event.Match{
		{ID: "none", Status: "in_progress"},
		{ID: "ten", Status: "in_progress", TableNumber: table(10)},
		{ID: "done", Status: "finished", TableNumber: table(1)},
		{ID: "two", Status: "in_progress", TableNumber: table(2)},
		{ID: "none2", Status: "in_progress"},
		{ID: "three", Status: "in_progress", TableNumber: table(3)},
	}}
	var ids []string
	for _, m := range e.MatchesInProgress() {
		ids = append(ids, m.ID)
	}
	if got, want := strings.Join(ids, ","), "two,three,ten,none,none2"; got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
	if e.Matches[0].ID != "none" {
		t.Error("the event's own match order must not change")
	}
}
