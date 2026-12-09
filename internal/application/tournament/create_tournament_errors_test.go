package tournament_test

import (
	"context"
	"errors"
	"testing"

	"table-tennis-backend/internal/application/tournament"
	"table-tennis-backend/internal/domain/errs"
	eventdomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
)

type brokenPlayerRepo struct{ *mockPlayerRepo }

func (brokenPlayerRepo) GetByIDs(context.Context, []string) ([]*playerDomain.Player, error) {
	return nil, errors.New("database down")
}

func TestCreateTournamentReportsErrors(t *testing.T) {
	tournaments := newMockEventRepo()
	uc := tournament.NewCreateTournamentUseCase(tournaments, newMockSubTourneyRepo(), brokenPlayerRepo{newMockPlayerRepo()}, newMockDivisionRepo())
	cmd := tournament.CreateTournamentCommand{
		Name: "T", SkipElo: true, StartDate: "2026-10-01", EndDate: "2026-10-02",
		Categories: map[tournament.Category]tournament.CategoryConfig{
			tournament.SinglesMen: {Auto: true, PlayerIDs: []string{"p1"}},
		},
	}

	if _, err := uc.Execute(context.Background(), cmd); err == nil {
		t.Fatal("a failed player load must not create a tournament with empty events")
	}

	// Bad input is the caller's fault, so it must not come out as a 500.
	cmd.Categories, cmd.StartDate = nil, "bad"
	if _, err := uc.Execute(context.Background(), cmd); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("bad date: got %v, want ErrInvalid", err)
	}
	cmd.StartDate = "2026-10-01"
	cmd.CustomEvents = []tournament.CustomEventConfig{{Name: "B", Range: eventdomain.EloRange{Min: 900, Max: 100}}}
	if _, err := uc.Execute(context.Background(), cmd); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("bad Elo range: got %v, want ErrInvalid", err)
	}
}
