//go:build ignore

package main

import (
	"context"
	"database/sql"
	"log"
	"os"

	"github.com/joho/godotenv"
	"table-tennis-backend/cmd/internal/migrate"
	"table-tennis-backend/internal/infrastructure/persistence/bun"
)

func main() {
	godotenv.Load()
	bun.ConnectMigration()
	ctx := context.Background()

	sqlText, err := os.ReadFile("cmd/migrations/089_drop_redundant_match_indexes.sql")
	if err != nil {
		log.Fatal("Failed to read migration file:", err)
	}

	ran, err := migrate.Apply(ctx, bun.DB.DB, "089_drop_redundant_match_indexes", func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, string(sqlText))
		return err
	})
	if err != nil {
		log.Fatal("Migration 089 failed: ", err)
	}
	if !ran {
		log.Println("Migration 089 already applied; nothing to do.")
		return
	}
	log.Println("Migration 089 completed successfully!")
}
