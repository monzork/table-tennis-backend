package event_test

import (
	"errors"
	"testing"

	"table-tennis-backend/internal/domain/event"
)

func liveSets(scores ...[2]int) []event.MatchSet {
	sets := make([]event.MatchSet, len(scores))
	for i, s := range scores {
		sets[i] = event.MatchSet{Number: i + 1, ScoreA: s[0], ScoreB: s[1]}
	}
	return sets
}

func TestStageRule_ValidateLiveSets(t *testing.T) {
	rule := event.StageRule{BestOf: 3, PointsToWin: 11, PointsMargin: 2}
	cases := []struct {
		name  string
		sets  []event.MatchSet
		valid bool
	}{
		{"nothing played", nil, true},
		{"set under way", liveSets([2]int{5, 3}), true},
		{"deuce", liveSets([2]int{12, 11}), true},
		{"extended set won", liveSets([2]int{13, 11}), true},
		{"match decided", liveSets([2]int{11, 3}, [2]int{11, 9}), true},
		{"decider under way", liveSets([2]int{11, 3}, [2]int{9, 11}, [2]int{2, 2}), true},
		{"negative", liveSets([2]int{-1, 0}), false},
		{"ran past the winning point", liveSets([2]int{15, 3}), false},
		{"earlier set unfinished", liveSets([2]int{5, 3}, [2]int{1, 0}), false},
		{"played after decided", liveSets([2]int{11, 3}, [2]int{11, 9}, [2]int{1, 0}), false},
		{"too many sets", liveSets([2]int{11, 3}, [2]int{9, 11}, [2]int{11, 2}, [2]int{0, 0}), false},
	}
	for _, tc := range cases {
		err := rule.ValidateLiveSets(tc.sets)
		if tc.valid && err != nil {
			t.Errorf("%s: unexpected error %v", tc.name, err)
		}
		if !tc.valid && !errors.Is(err, event.ErrInvalidLiveScore) {
			t.Errorf("%s: expected ErrInvalidLiveScore, got %v", tc.name, err)
		}
	}
}

func TestMatch_LiveSet(t *testing.T) {
	m := event.Match{MatchType: "singles", Status: "in_progress", Sets: liveSets([2]int{11, 4}, [2]int{3, 2})}
	if s := m.LiveSet(); s == nil || s.ScoreA != 3 || s.ScoreB != 2 {
		t.Errorf("expected the latest set, got %+v", s)
	}
	finished := m
	finished.Status = "finished"
	matchup := m
	matchup.MatchType = "teams"
	empty := m
	empty.Sets = nil
	for _, other := range []event.Match{finished, matchup, empty} {
		if s := other.LiveSet(); s != nil {
			t.Errorf("expected no live set, got %+v", s)
		}
	}
}
