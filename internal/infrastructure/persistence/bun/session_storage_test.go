package bun

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	_ "modernc.org/sqlite"
)

func TestSessionStorage(t *testing.T) {
	sqldb, err := sql.Open("sqlite", t.TempDir()+"/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer sqldb.Close()
	s, err := NewSessionStorage(context.Background(), bun.NewDB(sqldb, sqlitedialect.New()))
	if err != nil {
		t.Fatal(err)
	}
	get := func(key, want string) {
		t.Helper()
		got, err := s.Get(key)
		if err != nil || string(got) != want {
			t.Errorf("Get(%q) = %q, %v; want %q", key, got, err, want)
		}
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	get("missing", "")
	check(s.Set("a", []byte("one"), time.Hour))
	check(s.Set("a", []byte("two"), time.Hour))
	check(s.Set("old", []byte("x"), -time.Hour)) // no ttl: never expires
	get("a", "two")
	get("old", "x")
	check(s.Delete("a"))
	get("a", "")
	check(s.Reset())
	get("old", "")
	check(s.Close())
}
