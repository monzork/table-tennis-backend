package event

import (
	"errors"
	"testing"

	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/player"
)

func sets(scores ...[2]int) []MatchSet {
	out := make([]MatchSet, len(scores))
	for i, s := range scores {
		out[i] = MatchSet{Number: i + 1, ScoreA: s[0], ScoreB: s[1]}
	}
	return out
}

func TestValidateSets(t *testing.T) {
	bo5 := StageRule{BestOf: 5, PointsToWin: 11, PointsMargin: 2}
	tests := []struct {
		name string
		rule StageRule
		sets []MatchSet
		ok   bool
	}{
		{"clean 3-0", bo5, sets([2]int{11, 5}, [2]int{11, 7}, [2]int{11, 9}), true},
		{"deuce set", bo5, sets([2]int{14, 12}, [2]int{11, 0}, [2]int{11, 9}), true},
		{"live last set", bo5, sets([2]int{11, 5}, [2]int{4, 3}), true},
		{"empty", bo5, nil, true},
		{"set after clinch", bo5, sets([2]int{11, 1}, [2]int{11, 1}, [2]int{11, 1}, [2]int{11, 1}), false},
		{"both clinch (0-11x3 then 11-0x3)", bo5, sets([2]int{0, 11}, [2]int{0, 11}, [2]int{0, 11}, [2]int{11, 0}, [2]int{11, 0}, [2]int{11, 0}), false},
		{"impossible 30-5", bo5, sets([2]int{30, 5}), false},
		{"impossible 12-3", bo5, sets([2]int{12, 3}), false},
		{"13-10 overshoots margin", bo5, sets([2]int{13, 10}), false},
		{"unfinished set not last", bo5, sets([2]int{5, 3}, [2]int{11, 3}), false},
		{"negative", bo5, sets([2]int{-1, 11}), false},
		{"too many sets", StageRule{BestOf: 3, PointsToWin: 11, PointsMargin: 2}, sets([2]int{11, 1}, [2]int{1, 11}, [2]int{11, 1}, [2]int{1, 11}), false},
		{"even best of 4 needs 3", StageRule{BestOf: 4, PointsToWin: 11, PointsMargin: 2}, sets([2]int{11, 1}, [2]int{11, 1}, [2]int{1, 11}, [2]int{11, 1}), true},
		{"even best of 4 fifth set", StageRule{BestOf: 4, PointsToWin: 11, PointsMargin: 2}, sets([2]int{11, 1}, [2]int{11, 1}, [2]int{1, 11}, [2]int{1, 11}, [2]int{11, 1}), false},
		{"margin 0, first to 11", StageRule{BestOf: 3, PointsToWin: 11}, sets([2]int{11, 10}, [2]int{9, 11}, [2]int{11, 0}), true},
		{"margin 0, 12-9 impossible", StageRule{BestOf: 3, PointsToWin: 11}, sets([2]int{12, 9}), false},
		{"margin 0 tie is unfinished", StageRule{BestOf: 3, PointsToWin: 11}, sets([2]int{11, 11}, [2]int{11, 2}), false},
		{"margin 1", StageRule{BestOf: 3, PointsToWin: 11, PointsMargin: 1}, sets([2]int{11, 10}, [2]int{13, 11}), false},
		{"no points rule skips set checks", StageRule{BestOf: 3}, sets([2]int{30, 5}), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.rule.ValidateSets(tc.sets)
			if (err == nil) != tc.ok {
				t.Fatalf("ValidateSets() = %v, want ok=%v", err, tc.ok)
			}
			if err != nil && !errors.Is(err, errs.ErrInvalid) {
				t.Errorf("error should be errs.Invalid so handlers answer 4xx, got %v", err)
			}
		})
	}
}

func TestOutcomeStopsAtClinch(t *testing.T) {
	rule := StageRule{BestOf: 5, PointsToWin: 11, PointsMargin: 2}
	// B clinches first; later A sets must not flip the winner or the count.
	s := sets([2]int{0, 11}, [2]int{0, 11}, [2]int{0, 11}, [2]int{11, 0}, [2]int{11, 0}, [2]int{11, 0})
	if got := rule.Outcome(s).Winner; got != "B" {
		t.Errorf("winner = %q, want B", got)
	}
	if _, a, b := rule.SetWins(s); a != 0 || b != 3 {
		t.Errorf("SetWins = %d-%d, want 0-3", a, b)
	}
	// Even best-of: needed is BestOf/2+1.
	if needed, _, _ := (StageRule{BestOf: 4}).SetWins(nil); needed != 3 {
		t.Errorf("needed = %d, want 3", needed)
	}
}

func finishedMatch(stage, winner string) Match {
	return Match{
		ID: stage, Stage: stage, Status: StatusFinished, WinnerTeam: winner,
		TeamA: []*player.Player{{ID: "a"}}, TeamB: []*player.Player{{ID: "b"}},
	}
}

func TestPlacementBonus_GrandFinalAndTierFinals(t *testing.T) {
	de := &Event{Format: "double_elimination", Type: "singles", Matches: []Match{finishedMatch("grand_final", "B")}}
	got := PlacementEloBonus(de, nil)
	if got["b"] != FirstPlaceEloBonus || got["a"] != SecondPlaceEloBonus {
		t.Errorf("grand_final should pay champion/runner-up, got %v", got)
	}

	// A consolation bracket's final decides lower places: no podium bonus.
	ge := &Event{Format: "groups_elimination", Type: "singles", Matches: []Match{finishedMatch("tier1_final", "A")}}
	if got := PlacementEloBonus(ge, nil); len(got) != 0 {
		t.Errorf("tierN_final must not pay a podium bonus, got %v", got)
	}
}
