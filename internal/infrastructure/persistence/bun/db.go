package bun

import (
	"context"
	"database/sql"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	"github.com/uptrace/bun/driver/pgdriver"
	_ "modernc.org/sqlite"
)

var DB *bun.DB

// defaultMaxOpenConns is modest on purpose: hosted Postgres plans allow few
// connections and the app's queries are short. Override with DB_MAX_OPEN_CONNS.
const defaultMaxOpenConns = 10

// configurePool sizes the pool: idle connections match the open limit to avoid
// churn, but go away after a minute unused so a quiet app holds none.
func configurePool(db *sql.DB, maxOpen int) {
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxOpen)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(time.Minute)
}

// envInt reads a positive integer environment variable, or def.
func envInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
		return n
	}
	return def
}

// warnIfTLSUnverified logs when the DSN leaves the server certificate
// unchecked. pgdriver encrypts by default but, without sslmode=verify-ca or
// verify-full (or require with sslrootcert), does not verify who it talks to.
// It only reports: changing it would change which servers the app accepts.
func warnIfTLSUnverified(dsn string) {
	u, err := url.Parse(dsn)
	if err != nil {
		return
	}
	q := u.Query()
	switch q.Get("sslmode") {
	case "verify-ca", "verify-full":
		return
	case "require":
		if q.Get("sslrootcert") != "" {
			return
		}
	}
	slog.Warn("database TLS certificate is not verified; use sslmode=verify-full to verify it", "sslmode", q.Get("sslmode"))
}

// Connect opens the application's database with 30s read/write timeouts.
func Connect() { connect(30 * time.Second) }

// ConnectMigration opens the database for one-off migration scripts: no
// read/write timeout, so DDL and VALIDATE CONSTRAINT scans are not killed
// mid-statement. migrate.Apply bounds them with lock_timeout/statement_timeout.
func ConnectMigration() { connect(0) }

func connect(rwTimeout time.Duration) {
	var sqldb *sql.DB
	var bunDB *bun.DB

	dsn := os.Getenv("DATABASE_URL")
	if dsn != "" {
		// Clean DSN by removing channel_binding parameter
		if u, err := url.Parse(dsn); err == nil {
			q := u.Query()
			if q.Has("channel_binding") {
				q.Del("channel_binding")
				u.RawQuery = q.Encode()
				dsn = u.String()
			}
		}

		// Use PostgreSQL if DATABASE_URL is present
		warnIfTLSUnverified(dsn)
		// The timeouts come first so a timeout set in the DSN still wins. TLS is
		// left entirely to the DSN's sslmode.
		sqldb = sql.OpenDB(pgdriver.NewConnector(
			pgdriver.WithDialTimeout(5*time.Second),
			pgdriver.WithReadTimeout(rwTimeout),
			pgdriver.WithWriteTimeout(rwTimeout),
			pgdriver.WithDSN(dsn),
		))

		configurePool(sqldb, envInt("DB_MAX_OPEN_CONNS", defaultMaxOpenConns))

		bunDB = bun.NewDB(sqldb, pgdialect.New())
	} else {
		// Fallback to SQLite (local development)
		dbPath := os.Getenv("DB_PATH")
		if dbPath == "" {
			dbPath = "table_tennis.db"
		}
		var err error
		sqldb, err = sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)")
		if err != nil {
			slog.Error("Failed to open db", "err", err)
			os.Exit(1)
		}
		sqldb.SetMaxOpenConns(1) // SQLite works best with 1 connection when using modernc.org/sqlite
		bunDB = bun.NewDB(sqldb, sqlitedialect.New())
	}

	// Fail at startup, with a clear message, instead of on the first request.
	pingCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := sqldb.PingContext(pingCtx); err != nil {
		slog.Error("Failed to reach the database", "err", err)
		os.Exit(1)
	}

	DB = bunDB

	// Bun requires join-table models to be registered for any lookup
	DB.RegisterModel(
		(*EventParticipantModel)(nil),
		(*GroupParticipantModel)(nil),
		(*TeamModel)(nil),
		(*TeamPlayerModel)(nil),
	)

}
