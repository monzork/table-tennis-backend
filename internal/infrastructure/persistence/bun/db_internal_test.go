package bun

import (
	"bytes"
	"database/sql"
	"log/slog"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestEnvInt(t *testing.T) {
	t.Setenv("DB_X", "7")
	if got := envInt("DB_X", 3); got != 7 {
		t.Errorf("got %d", got)
	}
	for _, bad := range []string{"", "abc", "0", "-2"} {
		t.Setenv("DB_X", bad)
		if got := envInt("DB_X", 3); got != 3 {
			t.Errorf("%q: got %d, want default", bad, got)
		}
	}
}

func TestConfigurePool(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	configurePool(db, 4)
	if got := db.Stats().MaxOpenConnections; got != 4 {
		t.Errorf("MaxOpenConnections = %d", got)
	}
}

func TestWarnIfTLSUnverified(t *testing.T) {
	prev := slog.Default()
	defer slog.SetDefault(prev)
	warned := func(dsn string) bool {
		var buf bytes.Buffer
		slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
		warnIfTLSUnverified(dsn)
		return strings.Contains(buf.String(), "not verified")
	}
	for dsn, want := range map[string]bool{
		"postgres://u@h/db":                                 true,
		"postgres://u@h/db?sslmode=require":                 true,
		"postgres://u@h/db?sslmode=require&sslrootcert=/ca": false,
		"postgres://u@h/db?sslmode=verify-full":             false,
		"postgres://u@h/db?sslmode=verify-ca":               false,
		"://bad":                                            false,
	} {
		if got := warned(dsn); got != want {
			t.Errorf("%s: warned=%v, want %v", dsn, got, want)
		}
	}
}

func TestParseUUIDsAndLockKey(t *testing.T) {
	ids, err := parseUUIDs("00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002")
	if err != nil || len(ids) != 2 || ids[1].String() != "00000000-0000-0000-0000-000000000002" {
		t.Fatalf("parseUUIDs: %v %v", ids, err)
	}
	if _, err := parseUUIDs("00000000-0000-0000-0000-000000000001", "nope"); err == nil {
		t.Fatal("a malformed id must fail")
	}
	if lockKey("e", "a", "b", "group") != lockKey("e", "b", "a", "group") {
		t.Fatal("the key must not depend on which side a player is on")
	}
	if lockKey("e", "a", "b", "group") == lockKey("e", "a", "b", "final") {
		t.Fatal("stages must not share a key")
	}
}
