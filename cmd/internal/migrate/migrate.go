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
	"strings"
)

// Timeouts applied (SET LOCAL) to every transactional migration. A short
// lock_timeout makes a migration fail fast instead of queueing behind a long
// transaction and blocking all traffic to the table; the statement_timeout is
// generous because DDL and VALIDATE CONSTRAINT legitimately scan whole tables.
const (
	lockTimeout      = "5s"
	statementTimeout = "15min"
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

	if _, err := tx.ExecContext(ctx, "SET LOCAL lock_timeout = '"+lockTimeout+"'"); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "SET LOCAL statement_timeout = '"+statementTimeout+"'"); err != nil {
		return false, err
	}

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

// ApplyConcurrently is the non-transactional variant, for statements Postgres
// refuses inside a transaction block: CREATE INDEX CONCURRENTLY (no write lock
// on the table, unlike a plain CREATE INDEX). Each statement is sent on its own
// on one pinned connection, and name is recorded only after all of them succeed.
//
// Because there is no transaction, a crash midway can leave an INVALID index
// behind. Write statements as CREATE INDEX CONCURRENTLY IF NOT EXISTS and list
// the index names in indexes: any that exist but are not indisvalid are dropped
// first (so a re-run rebuilds them) and all are re-checked afterwards.
// A session-level advisory lock serialises concurrent runs.
// It reports whether the migration ran.
func ApplyConcurrently(ctx context.Context, db *sql.DB, name string, indexes, stmts []string) (bool, error) {
	if _, err := db.ExecContext(ctx, createTable); err != nil {
		return false, fmt.Errorf("create schema_migrations: %w", err)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Close()

	for _, set := range []string{"SET lock_timeout = '" + lockTimeout + "'", "SET statement_timeout = 0"} {
		if _, err := conn.ExecContext(ctx, set); err != nil {
			return false, err
		}
	}
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(hashtext($1))`, name); err != nil {
		return false, err
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtext($1))`, name) //nolint:errcheck

	var applied bool
	if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, name).Scan(&applied); err != nil {
		return false, err
	}
	if applied {
		return false, nil
	}
	for _, ix := range indexes {
		var invalid bool
		err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid WHERE c.relname = $1 AND NOT i.indisvalid)`, ix).Scan(&invalid)
		if err != nil {
			return false, err
		}
		if invalid {
			if _, err := conn.ExecContext(ctx, `DROP INDEX CONCURRENTLY `+pqIdent(ix)); err != nil {
				return false, fmt.Errorf("drop invalid index %s: %w", ix, err)
			}
		}
	}
	for _, stmt := range stmts {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return false, err
		}
	}
	for _, ix := range indexes {
		var valid bool
		err := conn.QueryRowContext(ctx, `SELECT i.indisvalid FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid WHERE c.relname = $1`, ix).Scan(&valid)
		if err != nil || !valid {
			return false, fmt.Errorf("index %s missing or INVALID after build (drop it and re-run): %v", ix, err)
		}
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, name); err != nil {
		return false, err
	}
	return true, nil
}

// pqIdent quotes an identifier.
func pqIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// SplitStatements splits a migration .sql file into single statements on ';'
// (comment lines dropped). Only for plain statements: no function bodies or
// string literals containing ';'.
func SplitStatements(sqlText string) []string {
	var body strings.Builder
	for _, line := range strings.Split(sqlText, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			body.WriteString(line + "\n")
		}
	}
	var out []string
	for _, stmt := range strings.Split(body.String(), ";") {
		if stmt = strings.TrimSpace(stmt); stmt != "" {
			out = append(out, stmt)
		}
	}
	return out
}
