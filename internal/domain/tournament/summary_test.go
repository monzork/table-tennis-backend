package tournament

import (
	"testing"

	"table-tennis-backend/internal/domain/event"
)

func TestSummary(t *testing.T) {
	empty := &Tournament{NumTables: 2, Events: []*event.Event{{NumTables: 6}}}
	if empty.TableCount() != 6 || empty.Metrics() != nil {
		t.Error(empty.TableCount(), empty.Metrics())
	}
	played := &Tournament{Events: []*event.Event{
		{Metrics: &event.TournamentMetrics{TotalMatchesPlayed: 1, TotalSetsPlayed: 3, AverageMatchDurationSeconds: 100, LongestMatchDurationSeconds: 100, LongestMatchID: "a"}},
		{Metrics: &event.TournamentMetrics{TotalMatchesPlayed: 3, TotalSetsPlayed: 9, AverageMatchDurationSeconds: 500, LongestMatchDurationSeconds: 900, LongestMatchID: "b"}},
	}}
	m := played.Metrics()
	if m.AverageMatchDurationSeconds != 400 || m.AverageSetsPerMatch != 3 || m.LongestMatchID != "b" {
		t.Errorf("%+v", m)
	}
}
