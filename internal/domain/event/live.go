package event

import (
	"errors"
	"fmt"
)

// ErrInvalidLiveScore marks a point-by-point score that could not have been
// reached by playing under the stage rule.
var ErrInvalidLiveScore = errors.New("invalid live score")

// ValidateLiveSets checks a score entered while the match is being played: every
// set but the last must be complete, no set may run past the point that ended
// it, and nothing may be played once the match is decided.
func (r StageRule) ValidateLiveSets(sets []MatchSet) error {
	needed, winsA, winsB := r.BestOf/2+1, 0, 0
	for i, s := range sets {
		if s.ScoreA < 0 || s.ScoreB < 0 {
			return fmt.Errorf("%w: set %d has a negative score", ErrInvalidLiveScore, i+1)
		}
		if winsA >= needed || winsB >= needed {
			return fmt.Errorf("%w: set %d comes after the match was decided", ErrInvalidLiveScore, i+1)
		}
		high, diff := s.ScoreA, s.ScoreA-s.ScoreB
		if s.ScoreB > high {
			high = s.ScoreB
		}
		if diff < 0 {
			diff = -diff
		}
		if high > r.PointsToWin && diff > r.PointsMargin {
			return fmt.Errorf("%w: set %d continued after it was won", ErrInvalidLiveScore, i+1)
		}
		complete := high >= r.PointsToWin && diff >= r.PointsMargin
		if !complete {
			if i < len(sets)-1 {
				return fmt.Errorf("%w: set %d is unfinished", ErrInvalidLiveScore, i+1)
			}
			continue
		}
		if s.ScoreA > s.ScoreB {
			winsA++
		} else {
			winsB++
		}
	}
	if len(sets) > r.BestOf {
		return fmt.Errorf("%w: more than %d sets", ErrInvalidLiveScore, r.BestOf)
	}
	return nil
}

// LiveSet is the points of the latest set of a match being played, or nil.
func (m Match) LiveSet() *MatchSet {
	isTeamMatchup := m.MatchType == "teams" && m.TeamMatchID == nil
	if m.Status != StatusInProgress || isTeamMatchup || len(m.Sets) == 0 {
		return nil
	}
	return &m.Sets[len(m.Sets)-1]
}
