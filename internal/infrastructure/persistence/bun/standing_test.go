package bun_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"table-tennis-backend/internal/domain/player"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"

	"github.com/google/uuid"
)

// Standing must agree with the position in the ranking list, ties included.
func TestStandingMatchesTheRankingList(t *testing.T) {
	repo := bunRepo.NewPlayerRepository(setupTestDB(t))
	ctx := context.Background()
	for i, elo := range []int16{1500, 1200, 1200, 1200, 900, 1600} {
		p := &player.Player{ID: uuid.NewString(), FirstName: fmt.Sprint("P", i), LastName: "X", Gender: "M",
			Birthdate: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), SinglesElo: elo, DoublesElo: 3000 - elo, Inactive: i == 5}
		if err := repo.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		if i == 5 {
			if err := repo.UpdateInactivity(ctx, []*player.Player{p}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for kind, list := range map[string]func(context.Context) ([]*player.Player, error){"singles": repo.GetAllSingles, "doubles": repo.GetAllDoubles} {
		all, err := list(ctx)
		if err != nil {
			t.Fatal(err)
		}
		position := 0
		for _, p := range all {
			want := 0
			if !p.Inactive {
				position++
				want = position
			}
			rank, total, err := repo.Standing(ctx, p.ID, kind)
			if err != nil || rank != want || total != 5 {
				t.Errorf("%s %s: rank %d of %d (%v), want %d of 5", kind, p.FirstName, rank, total, err, want)
			}
		}
	}
	if rank, _, err := repo.Standing(ctx, uuid.NewString(), "singles"); err != nil || rank != 0 {
		t.Error("unknown player", rank, err)
	}
}
