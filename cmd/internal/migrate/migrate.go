// Package migrate is the small shared helper for new cmd/migrate_0NN.go
// one-off scripts (086 and later). It records each applied migration in a
// schema_migrations table and runs the migration SQL plus that record in ONE
// transaction, so a script CI re-runs after a failed deploy either does
// nothing (already applied) or applies completely - never half.
//
// Scripts written before 086 do not use it and are not idempotent; they are
// safe only because CI runs each newly added script exactly once.
package migrate

import (
	"context"
	"database/sql"
	"fmt"
)

const createTable = `CREATE TABLE IF NOT EXISTS schema_migrations (
    name       text PRIMARY KEY,
    applied_at timestamptz NOT NULL DEFAULT now()
)`

// Apply runs fn inside a transaction and records name, unless name is already
// recorded. fn receives the transaction and should execute the migration SQL
// (and any pre-checks, returning an error to abort and roll back everything).
// It reports whether the migration ran.
func Apply(ctx context.Context, db *sql.DB, name string, fn func(ctx context.Context, tx *sql.Tx) error) (bool, error) {
	if _, err := db.ExecContext(ctx, createTable); err != nil {
		return false, fmt.Errorf("create schema_migrations: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	// Serialise concurrent runs of the same migration on the name row.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, name); err != nil {
		return false, err
	}
	var applied bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, name).Scan(&applied); err != nil {
		return false, err
	}
	if applied {
		return false, nil
	}
	if err := fn(ctx, tx); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, name); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
