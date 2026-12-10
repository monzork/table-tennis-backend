package migrate

import (
	"reflect"
	"testing"
)

// NOTE: Apply/ApplyConcurrently need a real Postgres (advisory locks, pg_index,
// SET LOCAL). The repo has no Postgres test harness (tests use in-memory
// SQLite, sqlmock and testcontainers are not dependencies), so the behavioural
// tests (second Apply is a no-op, failing fn leaves no schema_migrations row,
// concurrent Apply runs fn once) are not written here. Add them if a Postgres
// service container is introduced in CI.

func TestSplitStatements(t *testing.T) {
	in := "-- comment; with semicolon\nCREATE INDEX CONCURRENTLY a ON t (x);\n\n-- c\nCREATE INDEX CONCURRENTLY b ON t (y);\n"
	want := []string{"CREATE INDEX CONCURRENTLY a ON t (x)", "CREATE INDEX CONCURRENTLY b ON t (y)"}
	if got := SplitStatements(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}
