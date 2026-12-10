//go:build ignore

package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/joho/godotenv"
	"table-tennis-backend/cmd/internal/migrate"
	"table-tennis-backend/internal/infrastructure/persistence/bun"
)

// Apply only after confirming no matches violate the 083 rules; the pre-check
// below enforces that and aborts (rolling back, nothing recorded) otherwise.
func main() {
	godotenv.Load()
	bun.ConnectMigration()
	ctx := context.Background()

	sqlText, err := os.ReadFile("cmd/migrations/086_validate_match_checks.sql")
	if err != nil {
		log.Fatal("Failed to read migration file:", err)
	}

	ran, err := migrate.Apply(ctx, bun.DB.DB, "086_validate_match_checks", func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id::text, COALESCE(status, '<NULL>'), COALESCE(winner_team, '<NULL>')
			FROM matches
			WHERE status IS NULL
			   OR status NOT IN ('scheduled', 'in_progress', 'finished', 'double_forfeit')
			   OR (winner_team IS NOT NULL AND winner_team NOT IN ('', 'A', 'B'))
			LIMIT 50`)
		if err != nil {
			return err
		}
		defer rows.Close()
		var bad []string
		for rows.Next() {
			var id, status, winner string
			if err := rows.Scan(&id, &status, &winner); err != nil {
				return err
			}
			bad = append(bad, fmt.Sprintf("  match %s: status=%q winner_team=%q", id, status, winner))
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		if len(bad) > 0 {
			return fmt.Errorf("matches violate the 083 CHECK constraints (showing up to 50); fix them, then re-run:\n%s", strings.Join(bad, "\n"))
		}
		_, err = tx.ExecContext(ctx, string(sqlText))
		return err
	})
	if err != nil {
		log.Fatal("Migration 086 failed: ", err)
	}
	if !ran {
		log.Println("Migration 086 already applied; nothing to do.")
		return
	}
	log.Println("Migration 086 completed successfully!")
}
