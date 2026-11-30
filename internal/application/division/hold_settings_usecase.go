package division

import (
	"context"

	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/uow"
)

// HoldSettingsUseCase reads and changes the relegation protection setting.
type HoldSettingsUseCase struct {
	settings division.HoldSettingsRepository
	buffers  division.HoldBufferWriter
	tx       uow.TransactionManager
}

func NewHoldSettingsUseCase(settings division.HoldSettingsRepository, buffers division.HoldBufferWriter, tx uow.TransactionManager) *HoldSettingsUseCase {
	return &HoldSettingsUseCase{settings: settings, buffers: buffers, tx: tx}
}

func (uc *HoldSettingsUseCase) Get(ctx context.Context) (division.HoldSettings, error) {
	return uc.settings.GetHoldSettings(ctx)
}

// Save stores the setting and applies the new buffer to players who already
// hold a division, both or neither.
func (uc *HoldSettingsUseCase) Save(ctx context.Context, s division.HoldSettings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	return uc.tx.RunInTransaction(ctx, func(ctx context.Context) error {
		if err := uc.settings.SaveHoldSettings(ctx, s); err != nil {
			return err
		}
		return uc.buffers.ApplyDivisionBuffer(ctx, s.RelegationBuffer)
	})
}
