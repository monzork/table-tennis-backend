package event

import (
	"context"
	"errors"
	"testing"

	tournamentDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
)

// A knockout match is only stored once played, so the match counts alone let an
// event be finished with its final still to play.
func TestFinishNeedsTheKnockoutPlayed(t *testing.T) {
	var players []*playerDomain.Player
	for i, name := range []string{"Ana", "Bea", "Cris", "Dani"} {
		players = append(players, &playerDomain.Player{ID: name, FirstName: name, SinglesElo: int16(1400 - 100*i)})
	}
	match := func(stage, status string, a, b int) tournamentDomain.Match {
		m := tournamentDomain.Match{ID: stage + players[a].ID, MatchType: "singles", Stage: stage, Status: tournamentDomain.Status(status),
			TeamA: []*playerDomain.Player{players[a]}, TeamB: []*playerDomain.Player{players[b]}}
		if status == "finished" {
			m.WinnerTeam = "A"
		}
		return m
	}
	semis := []tournamentDomain.Match{match("semifinal", "finished", 0, 3), match("semifinal", "finished", 1, 2)}

	finish := func(matches []tournamentDomain.Match) error {
		repo := newMockRepo()
		repo.events["e"] = &tournamentDomain.Event{ID: "e", Type: "singles", Format: "elimination", Status: "in_progress",
			SkipElo: true, Participants: players, Matches: matches}
		uc := NewFinishTournamentUseCase(repo, &mockMatchRepo{finishedCount: 3}, newMockPlayerRepo(), &mockDivisionRepo{})
		return uc.Execute(context.Background(), "e")
	}

	var unplayed *UnplayedMatchError
	if err := finish(semis); !errors.As(err, &unplayed) || unplayed.PlayerA != "Ana" || unplayed.PlayerB != "Bea" {
		t.Errorf("final missing: %v", err)
	}
	if err := finish(append(semis, match("final", "finished", 0, 1))); err != nil {
		t.Errorf("final played: %v", err)
	}
	if err := finish(append(semis, match("final", "double_forfeit", 0, 1))); err != nil {
		t.Errorf("final forfeited by both: %v", err)
	}
	// Both semi-finalists forfeit: there is nobody to meet in the final.
	forfeited := []tournamentDomain.Match{semis[0], match("semifinal", "double_forfeit", 1, 2)}
	if err := finish(forfeited); err != nil {
		t.Errorf("one finalist only: %v", err)
	}
}
