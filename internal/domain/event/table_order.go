package event

import (
	"cmp"
	"slices"
)

// CompareTables orders table numbers ascending, with no table last.
func CompareTables(a, b *int) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return cmp.Compare(*a, *b)
}

// MatchesInProgress is the matches being played, ordered by table.
func (e *Event) MatchesInProgress() []Match {
	var playing []Match
	for _, m := range e.Matches {
		if m.Status == StatusInProgress {
			playing = append(playing, m)
		}
	}
	slices.SortStableFunc(playing, func(a, b Match) int { return CompareTables(a.TableNumber, b.TableNumber) })
	return playing
}
