package event

// TeamRubbersToWin is how many rubbers decide a team match (best of five).
const TeamRubbersToWin = 3

// SetWins counts the complete sets each side has won under the rule, and how
// many are needed to take the match.
func (r StageRule) SetWins(sets []MatchSet) (needed, winsA, winsB int) {
	needed = (r.BestOf / 2) + 1
	for _, s := range sets {
		diff := s.ScoreA - s.ScoreB
		if diff < 0 {
			diff = -diff
		}
		if (s.ScoreA >= r.PointsToWin || s.ScoreB >= r.PointsToWin) && diff >= r.PointsMargin {
			if s.ScoreA > s.ScoreB {
				winsA++
			} else if s.ScoreB > s.ScoreA {
				winsB++
			}
		}
	}
	return needed, winsA, winsB
}

// TeamMatchWinner is "A" or "B" once a side has enough rubbers, else "".
func TeamMatchWinner(rubbersA, rubbersB int) string {
	switch {
	case rubbersA >= TeamRubbersToWin:
		return "A"
	case rubbersB >= TeamRubbersToWin:
		return "B"
	}
	return ""
}
