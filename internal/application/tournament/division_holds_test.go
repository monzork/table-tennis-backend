package tournament

import (
	"context"
	"testing"

	divisionDomain "table-tennis-backend/internal/domain/division"
	eventdomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentdomain "table-tennis-backend/internal/domain/tournament"
)

type fakeDivisions struct{ divisionDomain.Repository }

func (fakeDivisions) GetAll(context.Context) ([]*divisionDomain.Division, error) {
	top := int16(1300)
	return []*divisionDomain.Division{
		{ID: "d1", Gender: "F", MinElo: 1300},
		{ID: "d2", Gender: "F", MinElo: 0, MaxElo: &top},
	}, nil
}

func (fakeDivisions) GetHoldSettings(context.Context) (divisionDomain.HoldSettings, error) {
	return divisionDomain.DefaultHoldSettings(), nil
}

func (fakeDivisions) SaveHoldSettings(context.Context, divisionDomain.HoldSettings) error { return nil }

type fakePlayers struct {
	playerDomain.Repository
	stored []*playerDomain.Player
}

func (f fakePlayers) GetByIDs(context.Context, []string) ([]*playerDomain.Player, error) {
	return f.stored, nil
}

type holdRecorder struct{ saved []*playerDomain.Player }

func (h *holdRecorder) UpdateDivisionHolds(_ context.Context, players []*playerDomain.Player) error {
	h.saved = players
	return nil
}

func TestUpdateDivisionHolds_PromotionIsProtected(t *testing.T) {
	stored := &playerDomain.Player{ID: "p1", Gender: "F", SinglesElo: 1376}
	recorder := &holdRecorder{}
	uc := NewApplyInactivityDecayUseCase(nil, fakePlayers{stored: []*playerDomain.Player{stored}}, nil).
		WithDivisionHolds(fakeDivisions{}, recorder, fakeDivisions{})

	entry := func(elo int16) []*playerDomain.Player {
		return []*playerDomain.Player{{ID: "p1", SinglesElo: elo}}
	}
	tour := &tournamentdomain.Tournament{Events: []*eventdomain.Event{
		{Type: "singles", AgeCategory: "open", Participants: entry(1209)},
		{Type: "singles", AgeCategory: "open", Participants: entry(1250)},
		{Type: "doubles", AgeCategory: "open", Participants: entry(100)},
	}}
	if err := uc.updateDivisionHolds(context.Background(), tour); err != nil {
		t.Fatal(err)
	}
	if len(recorder.saved) != 1 || stored.DivisionFloor != 1300 || stored.DivisionProtection != 2 {
		t.Fatalf("expected a protected promotion, got floor %d protection %d", stored.DivisionFloor, stored.DivisionProtection)
	}
}
