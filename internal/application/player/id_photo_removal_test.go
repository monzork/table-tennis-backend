package player_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"table-tennis-backend/internal/application/player"
	playerDomain "table-tennis-backend/internal/domain/player"
)

type fakeRemover struct {
	deleted []string
	err     error
}

func (f *fakeRemover) Delete(_ context.Context, path string) error {
	f.deleted = append(f.deleted, path)
	return f.err
}

func TestIDPhotosAreRemoved(t *testing.T) {
	ctx := context.Background()
	repo := newMockPlayerRepo()
	p, _ := playerDomain.NewPlayer("p1", "Ana", "Lopez", time.Now(), "F", "NIC", "", "")
	p.IDFrontPath, p.IDBackPath = "front-old", "back-old"
	_ = repo.Save(ctx, p)

	photos := &fakeRemover{}
	update := player.NewUpdatePlayerUseCase(repo).WithPhotoRemover(photos)
	if _, err := update.Execute(ctx, "p1", "", "", "", "", "", "", "", "", "", "", "front-new", "", 1000, 1000); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(photos.deleted, []string{"front-old"}) {
		t.Errorf("replace: deleted %v", photos.deleted)
	}

	// A storage failure must not fail the delete itself.
	photos = &fakeRemover{err: errors.New("storage down")}
	del := player.NewDeletePlayerUseCase(repo).WithPhotoRemover(photos)
	if err := del.Execute(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(photos.deleted, []string{"front-new", "back-old"}) {
		t.Errorf("delete: deleted %v", photos.deleted)
	}
	if err := del.Execute(ctx, "missing"); err == nil {
		t.Error("expected error for unknown player")
	}
}
