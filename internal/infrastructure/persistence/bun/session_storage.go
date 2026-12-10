package bun

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"
)

type sessionModel struct {
	bun.BaseModel `bun:"table:sessions"`
	Key           string `bun:"key,pk"`
	Value         []byte `bun:"value,notnull"`
	ExpiresAt     int64  `bun:"expires_at,notnull"` // Unix seconds, 0 = never
}

// SessionStorage keeps login sessions in the database (it satisfies
// fiber.Storage), so a restart or redeploy doesn't log everyone out.
type SessionStorage struct{ db *bun.DB }

// sessionOpTimeout bounds every storage call: the fiber.Storage-style interface
// carries no context, so a stuck database must not hang a request forever.
const sessionOpTimeout = 5 * time.Second

func opCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), sessionOpTimeout)
}

// NewSessionStorage creates the table if it is missing: local SQLite has no
// automatic migrations, and this way a deploy never runs without it.
func NewSessionStorage(ctx context.Context, db *bun.DB) (*SessionStorage, error) {
	_, err := db.NewCreateTable().Model((*sessionModel)(nil)).IfNotExists().Exec(ctx)
	return &SessionStorage{db}, err
}

// Get returns nil, nil for a missing or expired session.
func (s *SessionStorage) Get(key string) ([]byte, error) {
	ctx, cancel := opCtx()
	defer cancel()
	var m sessionModel
	err := s.db.NewSelect().Model(&m).Where("key = ?", key).
		Where("expires_at = 0 OR expires_at > ?", time.Now().Unix()).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return m.Value, err
}

// Set stores the session and drops the expired ones.
func (s *SessionStorage) Set(key string, value []byte, ttl time.Duration) error {
	ctx, cancel := opCtx()
	defer cancel()
	m := sessionModel{Key: key, Value: value}
	if ttl > 0 {
		m.ExpiresAt = time.Now().Add(ttl).Unix()
	}
	if _, err := s.db.NewInsert().Model(&m).On("CONFLICT (key) DO UPDATE").
		Set("value = EXCLUDED.value").Set("expires_at = EXCLUDED.expires_at").Exec(ctx); err != nil {
		return err
	}
	_, err := s.db.NewDelete().Model((*sessionModel)(nil)).
		Where("expires_at > 0 AND expires_at <= ?", time.Now().Unix()).Exec(ctx)
	return err
}

func (s *SessionStorage) Delete(key string) error {
	ctx, cancel := opCtx()
	defer cancel()
	_, err := s.db.NewDelete().Model((*sessionModel)(nil)).Where("key = ?", key).Exec(ctx)
	return err
}

func (s *SessionStorage) Reset() error {
	ctx, cancel := opCtx()
	defer cancel()
	_, err := s.db.NewDelete().Model((*sessionModel)(nil)).Where("1 = 1").Exec(ctx)
	return err
}

// Close does nothing: the database belongs to the application.
func (s *SessionStorage) Close() error { return nil }
