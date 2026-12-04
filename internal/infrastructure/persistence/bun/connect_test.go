package bun_test

import (
	"context"
	"path/filepath"
	"testing"

	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
)

func TestConnect(t *testing.T) {
	previous := bunRepo.DB
	t.Cleanup(func() { bunRepo.DB = previous })

	t.Run("sqlite when no DATABASE_URL", func(t *testing.T) {
		t.Setenv("DATABASE_URL", "")
		t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "x.db"))
		bunRepo.Connect()
		defer bunRepo.DB.Close()
		if got := bunRepo.DB.Dialect().Name().String(); got != "sqlite" {
			t.Errorf("dialect: %s", got)
		}
		if err := bunRepo.DB.PingContext(context.Background()); err != nil {
			t.Error(err)
		}
	})
}
