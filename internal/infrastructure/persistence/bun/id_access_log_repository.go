package bun

import (
	"context"
	"time"

	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/player"

	"github.com/uptrace/bun"
)

type IDAccessModel struct {
	bun.BaseModel `bun:"table:id_access_log"`

	ID            string    `bun:"id,pk"`
	AdminUsername string    `bun:"admin_username,notnull"`
	PlayerID      string    `bun:"player_id,notnull"`
	Action        string    `bun:"action,notnull"`
	TournamentID  string    `bun:"tournament_id,nullzero"`
	CreatedAt     time.Time `bun:"created_at,notnull"`
}

type IDAccessLogRepository struct{ db *bun.DB }

func NewIDAccessLogRepository(db *bun.DB) *IDAccessLogRepository {
	return &IDAccessLogRepository{db: db}
}

func (r *IDAccessLogRepository) Record(ctx context.Context, entries []player.IDAccess) error {
	if len(entries) == 0 {
		return nil
	}
	now := time.Now().UTC()
	models := make([]IDAccessModel, len(entries))
	for i, e := range entries {
		models[i] = IDAccessModel{ID: idgen.Generate(), AdminUsername: e.AdminUsername, PlayerID: e.PlayerID, Action: e.Action, TournamentID: e.TournamentID, CreatedAt: now}
	}
	_, err := ExtractDB(ctx, r.db).NewInsert().Model(&models).Exec(ctx)
	return err
}
