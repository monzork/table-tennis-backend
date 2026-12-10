//go:build ignore

package main

import (
	"context"
	"log"
	"os"

	"github.com/joho/godotenv"
	"table-tennis-backend/internal/infrastructure/persistence/bun"
)

// Already applied in production. Its indexes were built without CONCURRENTLY;
// new index migrations must use migrate.ApplyConcurrently instead.
func main() {
	godotenv.Load()
	bun.Connect()
	ctx := context.Background()

	sql, err := os.ReadFile("cmd/migrations/084_perf_indexes.sql")
	if err != nil {
		log.Fatal("Failed to read migration file:", err)
	}

	_, err = bun.DB.ExecContext(ctx, string(sql))
	if err != nil {
		log.Fatal("Migration failed:", err)
	}

	log.Println("Migration 084 completed successfully!")
}
