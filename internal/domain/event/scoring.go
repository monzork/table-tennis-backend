package event

import "table-tennis-backend/internal/domain/errs"

// TeamRubbersToWin is how many rubbers decide a team match (best of five).
const TeamRubbersToWin = 3

// setDecided reports whether the set is over under the rule: a side has reached
// PointsToWin and leads by at least the margin (at least one point, so a tie is
// never decided).
func (r StageRule) setDecided(s MatchSet) bool {
	hi, lo := max(s.ScoreA, s.ScoreB), min(s.ScoreA, s.ScoreB)
	return hi >= r.PointsToWin && hi-lo >= max(r.PointsMargin, 1)
}

// SetWins counts the complete sets each side has won under the rule, and how
// many are needed to take the match. With a best-of set, counting stops at the set that clinches
// the match, so sets recorded after it cannot change the outcome.
func (r StageRule) SetWins(sets []MatchSet) (needed, winsA, winsB int) {
	needed = (r.BestOf / 2) + 1
	for _, s := range sets {
		if r.BestOf > 0 && (winsA >= needed || winsB >= needed) {
			break
		}
		if r.setDecided(s) {
			if s.ScoreA > s.ScoreB {
				winsA++
			} else {
				winsB++
			}
		}
	}
	return needed, winsA, winsB
}

// ValidateSets rejects set lists that cannot have been played under the rule:
// negative scores, more sets than the best-of allows, any set after the match
// was clinched, a decided set whose winner overshoots (30-5, 12-3, 13-10: play
// ends at max(PointsToWin, loser+margin)), and an unfinished set anywhere but
// last (a live score for the set in play is allowed).
func (r StageRule) ValidateSets(sets []MatchSet) error {
	if r.BestOf > 0 && len(sets) > r.BestOf {
		return errs.Invalid("a best of %d match has at most %d sets", r.BestOf, r.BestOf)
	}
	needed, winsA, winsB := (r.BestOf/2)+1, 0, 0
	for i, s := range sets {
		if s.ScoreA < 0 || s.ScoreB < 0 {
			return errs.Invalid("set %d: scores cannot be negative", i+1)
		}
		if r.BestOf > 0 && (winsA >= needed || winsB >= needed) {
			return errs.Invalid("set %d was played after the match was decided", i+1)
		}
		if r.PointsToWin <= 0 {
			continue
		}
		if !r.setDecided(s) {
			if i != len(sets)-1 && (s.ScoreA != 0 || s.ScoreB != 0) {
				return errs.Invalid("set %d (%d-%d) is not finished", i+1, s.ScoreA, s.ScoreB)
			}
			continue
		}
		hi, lo := max(s.ScoreA, s.ScoreB), min(s.ScoreA, s.ScoreB)
		if want := max(r.PointsToWin, lo+max(r.PointsMargin, 1)); hi != want {
			return errs.Invalid("set %d (%d-%d) is not a possible score: the winner finishes on %d", i+1, s.ScoreA, s.ScoreB, want)
		}
		if s.ScoreA > s.ScoreB {
			winsA++
		} else {
			winsB++
		}
	}
	return nil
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
