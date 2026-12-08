package tournament

import "table-tennis-backend/internal/domain/event"

// TableCount is the most tables the tournament or any of its events uses.
func (t *Tournament) TableCount() int {
	n := t.NumTables
	for _, e := range t.Events {
		n = max(n, e.NumTables)
	}
	return n
}

// Metrics adds up the metrics of the tournament's events, or nil when no match
// has been played.
func (t *Tournament) Metrics() *event.TournamentMetrics {
	var all event.TournamentMetrics
	var duration int
	for _, e := range t.Events {
		m := e.Metrics
		if m == nil {
			continue
		}
		all.TotalMatchesPlayed += m.TotalMatchesPlayed
		all.TotalSetsPlayed += m.TotalSetsPlayed
		all.TotalPointsScored += m.TotalPointsScored
		all.CleanSweeps += m.CleanSweeps
		all.DecidingSets += m.DecidingSets
		all.Walkovers += m.Walkovers
		if m.LongestMatchDurationSeconds > all.LongestMatchDurationSeconds {
			all.LongestMatchDurationSeconds = m.LongestMatchDurationSeconds
			all.LongestMatchID = m.LongestMatchID
		}
		duration += m.AverageMatchDurationSeconds * m.TotalMatchesPlayed
	}
	played := all.TotalMatchesPlayed
	if played == 0 {
		return nil
	}
	all.AverageMatchDurationSeconds = duration / played
	all.AveragePointsPerMatch = float64(all.TotalPointsScored) / float64(played)
	all.AverageSetsPerMatch = float64(all.TotalSetsPlayed) / float64(played)
	return &all
}
