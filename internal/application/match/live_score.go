package match

import (
	"context"
	"errors"
	"slices"

	"table-tennis-backend/internal/domain/errs"

	"table-tennis-backend/internal/domain/event"
)

var (
	// ErrScoreConflict means the stored score is no longer the one the caller
	// was editing, e.g. a second device or an admin changed it.
	ErrScoreConflict = errors.New("the score was changed elsewhere")
	// ErrMatchClosed means the match already has a result; only an admin may change it.
	ErrMatchClosed = errs.Invalid("the match is already finished")
	// ErrTeamMatchup means the match is a team tie, which is scored through its rubbers.
	ErrTeamMatchup = errors.New("team matches are scored one rubber at a time")
)

// ExecuteLive stores a point-by-point score. base is the score the caller last
// saw and sets is the new one. The match finishes by itself once sets decide it.
// It returns the match as stored (also alongside ErrScoreConflict and
// ErrMatchClosed) and whether anything changed.
func (uc *UpdateMatchScoreUseCase) ExecuteLive(
	ctx context.Context,
	matchID string,
	base, sets []event.MatchSet,
) (*event.Match, bool, error) {
	m, err := uc.matchRepo.GetByID(ctx, matchID)
	if err != nil {
		return nil, false, errs.NotFound("match not found: %w", err)
	}
	if m.MatchType == "teams" && m.TeamMatchID == nil {
		return nil, false, ErrTeamMatchup
	}
	// A retry after a lost response must succeed without writing again.
	if sameScore(m.Sets, sets) {
		return m, false, nil
	}
	if m.Status == event.StatusFinished || m.Status == event.StatusDoubleForfeit {
		return m, false, ErrMatchClosed
	}
	if !sameScore(m.Sets, base) {
		return m, false, ErrScoreConflict
	}

	t, err := uc.tournamentRepo.GetMeta(ctx, m.EventID)
	if err != nil {
		return nil, false, errs.NotFound("event not found: %w", err)
	}
	if t.Status == event.StatusFinished {
		return m, false, ErrMatchClosed
	}
	rule := t.GetEffectiveStageRule(m.Stage)
	if err := rule.ValidateLiveSets(sets); err != nil {
		return nil, false, err
	}
	if err := uc.matchRepo.UpdateScore(ctx, matchID, sets, rule, false); err != nil {
		return nil, false, err
	}

	updated, err := uc.matchRepo.GetByID(ctx, matchID)
	if err != nil {
		return nil, false, err
	}
	// Standings only count finished matches, so points alone change nothing.
	if updated.Status == event.StatusFinished {
		uc.groupResultChanged(ctx, m.EventID, m.Stage)
	}
	return updated, true, nil
}

func sameScore(a, b []event.MatchSet) bool {
	return slices.EqualFunc(a, b, func(x, y event.MatchSet) bool {
		return x.ScoreA == y.ScoreA && x.ScoreB == y.ScoreB
	})
}
