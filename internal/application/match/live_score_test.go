package match_test

import (
	"context"
	"errors"
	"testing"

	"table-tennis-backend/internal/application/match"
	eventDomain "table-tennis-backend/internal/domain/event"
)

func TestUpdateMatchScoreUseCase_ExecuteLive(t *testing.T) {
	ctx := context.Background()
	matchRepo, eventRepo := newMockMatchRepo(), newMockEventRepo()
	eventRepo.events["open"] = &eventDomain.Event{ID: "open", Status: "in_progress"}
	eventRepo.events["closed"] = &eventDomain.Event{ID: "closed", Status: "finished"}
	add := func(m eventDomain.Match) { matchRepo.matches[m.ID] = &m }
	add(eventDomain.Match{ID: "live", EventID: "open", MatchType: "singles", Status: "in_progress", Stage: "group"})
	add(eventDomain.Match{ID: "done", EventID: "open", MatchType: "singles", Status: "finished"})
	add(eventDomain.Match{ID: "old", EventID: "closed", MatchType: "singles", Status: "in_progress"})
	add(eventDomain.Match{ID: "orphan", EventID: "missing", MatchType: "singles", Status: "in_progress"})
	add(eventDomain.Match{ID: "tie", EventID: "open", MatchType: "teams", Status: "in_progress"})
	uc := match.NewUpdateMatchScoreUseCase(matchRepo, eventRepo)

	score := func(a, b int) []eventDomain.MatchSet {
		return []eventDomain.MatchSet{{Number: 1, ScoreA: a, ScoreB: b}}
	}

	if _, changed, err := uc.ExecuteLive(ctx, "live", nil, score(1, 0)); err != nil || !changed {
		t.Fatalf("expected the point saved, changed=%v err=%v", changed, err)
	}
	if _, changed, err := uc.ExecuteLive(ctx, "live", nil, score(1, 0)); err != nil || changed {
		t.Errorf("a retry must be a no-op, changed=%v err=%v", changed, err)
	}

	failures := []struct {
		name, id   string
		base, sets []eventDomain.MatchSet
		want       error
	}{
		{"stale base", "live", nil, score(0, 1), match.ErrScoreConflict},
		{"impossible score", "live", score(1, 0), score(30, 0), eventDomain.ErrInvalidLiveScore},
		{"finished match", "done", nil, score(1, 0), match.ErrMatchClosed},
		{"finished event", "old", nil, score(1, 0), match.ErrMatchClosed},
		{"team tie", "tie", nil, score(1, 0), match.ErrTeamMatchup},
		{"unknown match", "nope", nil, score(1, 0), nil},
		{"unknown event", "orphan", nil, score(1, 0), nil},
	}
	for _, f := range failures {
		_, changed, err := uc.ExecuteLive(ctx, f.id, f.base, f.sets)
		if err == nil || changed || (f.want != nil && !errors.Is(err, f.want)) {
			t.Errorf("%s: expected %v, got changed=%v err=%v", f.name, f.want, changed, err)
		}
	}
}
