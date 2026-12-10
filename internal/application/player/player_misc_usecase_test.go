package player_test

import (
	"context"
	"errors"
	"testing"

	"table-tennis-backend/internal/application/player"
	playerDomain "table-tennis-backend/internal/domain/player"
)

// scriptedRepo overrides the calls these tests need to control or fail.
type scriptedRepo struct {
	*mockPlayerRepo
	getAllErr   error
	saveErr     error
	rank, total int
	standingErr error
}

func (r *scriptedRepo) GetAll(ctx context.Context) ([]*playerDomain.Player, error) {
	if r.getAllErr != nil {
		return nil, r.getAllErr
	}
	return r.mockPlayerRepo.GetAll(ctx)
}

func (r *scriptedRepo) Save(ctx context.Context, p *playerDomain.Player) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	return r.mockPlayerRepo.Save(ctx, p)
}

func (r *scriptedRepo) Standing(context.Context, string, string) (int, int, error) {
	return r.rank, r.total, r.standingErr
}

type fakeExporter struct {
	got []playerDomain.Roster
	err error
}

func (f *fakeExporter) Export(rosters []playerDomain.Roster) ([]byte, error) {
	f.got = rosters
	return []byte("doc"), f.err
}

func TestExportPlayersUseCase(t *testing.T) {
	ctx := context.Background()
	repo := &scriptedRepo{mockPlayerRepo: newMockPlayerRepo()}
	repo.players["a"] = &playerDomain.Player{ID: "a", FirstName: "Ana", Gender: "F", SinglesElo: 900}
	repo.players["b"] = &playerDomain.Player{ID: "b", FirstName: "Beto", Gender: "M", SinglesElo: 800}

	t.Run("hands the rosters to the exporter", func(t *testing.T) {
		ex := &fakeExporter{}
		out, err := player.NewExportPlayersUseCase(repo, ex).Execute(ctx)
		if err != nil || string(out) != "doc" {
			t.Fatalf("got %q, %v", out, err)
		}
		if len(ex.got) != 2 || ex.got[0].Gender != "M" || len(ex.got[0].Entries) != 1 || len(ex.got[1].Entries) != 1 {
			t.Errorf("rosters: %+v", ex.got)
		}
	})
	t.Run("a repository error is returned and nothing is exported", func(t *testing.T) {
		boom := errors.New("db down")
		ex := &fakeExporter{}
		_, err := player.NewExportPlayersUseCase(&scriptedRepo{mockPlayerRepo: repo.mockPlayerRepo, getAllErr: boom}, ex).Execute(ctx)
		if !errors.Is(err, boom) || ex.got != nil {
			t.Errorf("err=%v exported=%v", err, ex.got)
		}
	})
	t.Run("an exporter error is returned", func(t *testing.T) {
		boom := errors.New("render failed")
		if _, err := player.NewExportPlayersUseCase(repo, &fakeExporter{err: boom}).Execute(ctx); !errors.Is(err, boom) {
			t.Errorf("err=%v", err)
		}
	})
}

func TestGetPlayerRankUseCase(t *testing.T) {
	ctx := context.Background()
	rank, total, err := player.NewGetPlayerRankUseCase(&scriptedRepo{mockPlayerRepo: newMockPlayerRepo(), rank: 12, total: 156}).Execute(ctx, "p", "singles")
	if err != nil || rank != 12 || total != 156 {
		t.Errorf("got %d of %d, %v", rank, total, err)
	}
	boom := errors.New("db down")
	if _, _, err := player.NewGetPlayerRankUseCase(&scriptedRepo{mockPlayerRepo: newMockPlayerRepo(), standingErr: boom}).Execute(ctx, "p", "doubles"); !errors.Is(err, boom) {
		t.Errorf("err=%v", err)
	}
}

func TestSetPlayerInactiveUseCase(t *testing.T) {
	ctx := context.Background()
	repo := &scriptedRepo{mockPlayerRepo: newMockPlayerRepo()}
	repo.players["p"] = &playerDomain.Player{ID: "p"}
	uc := player.NewSetPlayerInactiveUseCase(repo)

	p, err := uc.Execute(ctx, "p", true)
	if err != nil || !p.Inactive || !repo.players["p"].Inactive {
		t.Fatalf("deactivate: %+v, %v", p, err)
	}
	if p, err = uc.Execute(ctx, "p", false); err != nil || p.Inactive || repo.players["p"].Inactive {
		t.Fatalf("reactivate: %+v, %v", p, err)
	}
	if _, err := uc.Execute(ctx, "missing", true); err == nil {
		t.Error("an unknown player is an error")
	}
	repo.saveErr = errors.New("write failed")
	if _, err := uc.Execute(ctx, "p", true); !errors.Is(err, repo.saveErr) {
		t.Errorf("a failed save is returned: %v", err)
	}
}
