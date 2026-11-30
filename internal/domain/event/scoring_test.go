package event

import "testing"

func TestStageRule_SetWins(t *testing.T) {
	rule := StageRule{BestOf: 5, PointsToWin: 11, PointsMargin: 2}
	needed, a, b := rule.SetWins([]MatchSet{{ScoreA: 11, ScoreB: 5}, {ScoreA: 10, ScoreB: 12}, {ScoreA: 11, ScoreB: 10}, {ScoreA: 7, ScoreB: 3}})
	if needed != 3 || a != 1 || b != 1 {
		t.Errorf("only finished sets count: needed %d, %d-%d", needed, a, b)
	}
}

func TestTeamMatchWinner(t *testing.T) {
	if TeamMatchWinner(3, 1) != "A" || TeamMatchWinner(2, 3) != "B" || TeamMatchWinner(2, 2) != "" {
		t.Error("three rubbers decide a team match")
	}
}
