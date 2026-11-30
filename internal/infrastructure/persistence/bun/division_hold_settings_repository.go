package bun

import (
	"context"
	"database/sql"
	"errors"

	"table-tennis-backend/internal/domain/division"

	"github.com/uptrace/bun"
)

// DivisionHoldSettingsModel is a single row (id = "default").
type DivisionHoldSettingsModel struct {
	bun.BaseModel `bun:"table:division_hold_settings"`

	ID                    string `bun:"id,pk"`
	ProtectionTournaments int16  `bun:"protection_tournaments,notnull"`
	RelegationBuffer      int16  `bun:"relegation_buffer,notnull"`
}

const divisionHoldSettingsRowID = "default"

func (r *DivisionRepository) GetHoldSettings(ctx context.Context) (division.HoldSettings, error) {
	var m DivisionHoldSettingsModel
	err := ExtractDB(ctx, r.db).NewSelect().Model(&m).Where("id = ?", divisionHoldSettingsRowID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return division.DefaultHoldSettings(), nil
	}
	if err != nil {
		return division.HoldSettings{}, err
	}
	return division.HoldSettings{ProtectionTournaments: m.ProtectionTournaments, RelegationBuffer: m.RelegationBuffer}, nil
}

func (r *DivisionRepository) SaveHoldSettings(ctx context.Context, s division.HoldSettings) error {
	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		model := &DivisionHoldSettingsModel{
			ID:                    divisionHoldSettingsRowID,
			ProtectionTournaments: s.ProtectionTournaments,
			RelegationBuffer:      s.RelegationBuffer,
		}
		if _, err := tx.NewInsert().Model(model).
			On("CONFLICT (id) DO UPDATE").
			Set("protection_tournaments = EXCLUDED.protection_tournaments, relegation_buffer = EXCLUDED.relegation_buffer").
			Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewUpdate().
			TableExpr("players").
			Set("division_buffer = ?", s.RelegationBuffer).
			Where("division_floor > 0").
			Exec(ctx)
		return err
	})
}
