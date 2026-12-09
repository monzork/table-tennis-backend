package event

import (
	"context"
	"slices"
	"testing"

	eventdomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
)

func TestResyncKnockout(t *testing.T) {
	mk := func(id string, elo int16) *playerDomain.Player {
		return &playerDomain.Player{ID: id, FirstName: id, SinglesElo: elo}
	}
	a1, a2, b1, b2 := mk("a1", 1400), mk("a2", 1300), mk("b1", 1200), mk("b2", 1100)
	match := func(id, stage, status string, p, q *playerDomain.Player) eventdomain.Match {
		return eventdomain.Match{
			ID: id, MatchType: "singles", Stage: stage, Status: eventdomain.Status(status), WinnerTeam: "A",
			TeamA: []*playerDomain.Player{p}, TeamB: []*playerDomain.Player{q},
		}
	}

	for _, tc := range []struct {
		name    string
		pairs   [2]*playerDomain.Player // the saved final
		status  string
		deleted bool
	}{
		{"final still matches the group winners", [2]*playerDomain.Player{a1, b1}, "scheduled", false},
		{"unplayed final with a stale qualifier is redrawn", [2]*playerDomain.Player{a2, b1}, "scheduled", true},
		{"played final is never thrown away", [2]*playerDomain.Player{a2, b1}, "finished", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, matchRepo := newMockRepo(), &mockMatchRepo{}
			repo.events["t1"] = &eventdomain.Event{
				ID: "t1", Status: "in_progress", Type: "singles", Format: "groups_elimination", GroupPassCount: 1,
				Participants: []*playerDomain.Player{a1, a2, b1, b2},
				Groups: []eventdomain.Group{
					{ID: "ga", Name: "Group A", Players: []*playerDomain.Player{a1, a2}},
					{ID: "gb", Name: "Group B", Players: []*playerDomain.Player{b1, b2}},
				},
				Matches: []eventdomain.Match{
					match("g1", "group", "finished", a1, a2),
					match("g2", "group", "finished", b1, b2),
					match("f1", "final", tc.status, tc.pairs[0], tc.pairs[1]),
				},
			}
			uc := NewStartKnockoutStageUseCase(repo, matchRepo, &mockDivisionRepo{})

			// Execute reloads the event from the mock, which still holds the old
			// final, so only what Resync asked to delete is asserted here.
			if err := uc.Resync(context.Background(), "t1"); err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(matchRepo.deletedIDs, "f1"); got != tc.deleted {
				t.Errorf("deleted = %v, want %v", got, tc.deleted)
			}
		})
	}
}
