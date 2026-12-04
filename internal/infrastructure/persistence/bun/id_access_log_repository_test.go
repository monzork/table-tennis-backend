package bun_test

import (
	"context"
	"testing"

	"table-tennis-backend/internal/domain/player"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
)

func TestIDAccessLogRepository(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	repo := bunRepo.NewIDAccessLogRepository(db)
	entry := player.IDAccess{AdminUsername: "boss", PlayerID: "p1", Action: player.IDAccessView}

	if err := repo.Record(ctx, []player.IDAccess{entry}); err == nil {
		t.Fatal("expected error without the table")
	}
	if _, err := db.NewCreateTable().Model((*bunRepo.IDAccessModel)(nil)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := repo.Record(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := repo.Record(ctx, []player.IDAccess{entry, entry}); err != nil {
		t.Fatal(err)
	}
	if n, err := db.NewSelect().Model((*bunRepo.IDAccessModel)(nil)).Where("admin_username = 'boss'").Count(ctx); err != nil || n != 2 {
		t.Errorf("count = %d, %v", n, err)
	}
}
