package bun_test

import (
	"context"
	"testing"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

func BenchmarkEventLoad(b *testing.B) {
	t := &testing.T{}
	f := newMatchTestFixture(t)
	ctx := context.Background()
	for i := 0; i < 120; i++ {
		m := f.newMatch(t, "group")
		m.TeamA, m.TeamB = []*player.Player{f.players[0]}, []*player.Player{f.players[1]}
		if err := f.matchRepo.Save(ctx, m); err != nil {
			b.Fatal(err)
		}
		sets := []event.MatchSet{{Number: 1, ScoreA: 11, ScoreB: 5}, {Number: 2, ScoreA: 11, ScoreB: 7}, {Number: 3, ScoreA: 11, ScoreB: 9}}
		if err := f.matchRepo.UpdateScore(ctx, m.ID, sets, event.StageRule{BestOf: 5, PointsToWin: 11, PointsMargin: 2}, false); err != nil {
			b.Fatal(err)
		}
	}
	for name, load := range map[string]func(context.Context, string) (*event.Event, error){"full": f.eventRepo.GetByID, "meta": f.eventRepo.GetMeta} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := load(ctx, f.tournament.ID); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
