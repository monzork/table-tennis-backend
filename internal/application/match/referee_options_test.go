package match_test

import (
	"context"
	"strings"
	"testing"

	"table-tennis-backend/internal/application/match"
	eventDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
)

func TestScoreFormView_OffersTournamentOfficialsAsReferees(t *testing.T) {
	matchRepo, eventRepo, playerRepo := newMockMatchRepo(), newMockEventRepo(), newMockPlayerRepo()
	ana, bea, ref := &playerDomain.Player{ID: "ana"}, &playerDomain.Player{ID: "bea"}, &playerDomain.Player{ID: "ref"}
	playerRepo.players = map[string]*playerDomain.Player{"ana": ana, "bea": bea, "ref": ref}
	eventRepo.events["ev"] = &eventDomain.Event{ID: "ev", Type: "singles", Participants: []*playerDomain.Player{ana, bea}}
	createUC := match.NewCreateMatchUseCase(matchRepo, playerRepo, eventRepo, newMockDivisionRepo())
	teamUC := match.NewTeamMatchOrchestratorUseCase(matchRepo)
	uc := match.NewGetScoreFormViewUseCase(matchRepo, eventRepo, playerRepo, createUC, teamUC)
	matchRepo.matches["00000000-0000-0000-0000-000000000001"] = &eventDomain.Match{
		ID: "00000000-0000-0000-0000-000000000001", EventID: "ev", MatchType: "singles",
		TeamA: []*playerDomain.Player{ana}, TeamB: []*playerDomain.Player{bea},
	}

	options := func(officials ...string) string {
		t.Helper()
		eventRepo.officials = nil
		for _, id := range officials {
			eventRepo.officials = append(eventRepo.officials, eventDomain.ParticipantSnapshot{PlayerID: id})
		}
		view, err := uc.Execute(context.Background(), "00000000-0000-0000-0000-000000000001", "ev", "group", 5, "ana", "bea")
		if err != nil {
			t.Fatalf("execute: %v", err)
		}
		var ids []string
		for _, p := range view.Participants {
			ids = append(ids, p.ID)
		}
		return strings.Join(ids, ",")
	}

	for _, tc := range []struct {
		officials []string
		want      string
	}{
		{nil, "ana,bea"},
		{[]string{"ref"}, "ref,ana,bea"},  // an official who plays elsewhere
		{[]string{"bea"}, "ana,bea"},      // already listed as a player
		{[]string{"error_id"}, "ana,bea"}, // players are still offered
	} {
		if got := options(tc.officials...); got != tc.want {
			t.Errorf("officials %v: expected %q, got %q", tc.officials, tc.want, got)
		}
	}

	eventRepo.officialsErr = context.DeadlineExceeded
	if got := options("ref"); got != "ana,bea" {
		t.Errorf("a failed lookup must keep the players, got %q", got)
	}
}
