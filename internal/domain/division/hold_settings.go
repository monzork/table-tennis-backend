package division

import (
	"context"
	"errors"
)

var ErrInvalidHoldSettings = errors.New("protected tournaments must be 0-100 and the margin 0-1000")

// Validate rejects settings outside sensible limits.
func (s HoldSettings) Validate() error {
	if s.ProtectionTournaments < 0 || s.ProtectionTournaments > 100 || s.RelegationBuffer < 0 || s.RelegationBuffer > 1000 {
		return ErrInvalidHoldSettings
	}
	return nil
}

// HoldSettings is the single admin-configurable relegation protection, the
// same for every division.
type HoldSettings struct {
	// ProtectionTournaments is how many tournaments a promoted player keeps the
	// new division for, whatever their rating does.
	ProtectionTournaments int16
	// RelegationBuffer is how far below a division's minimum an unprotected
	// player may fall and still keep it.
	RelegationBuffer int16
}

// DefaultHoldSettings matches migration 079.
func DefaultHoldSettings() HoldSettings {
	return HoldSettings{ProtectionTournaments: 2, RelegationBuffer: 40}
}

type HoldSettingsRepository interface {
	GetHoldSettings(ctx context.Context) (HoldSettings, error)
	SaveHoldSettings(ctx context.Context, s HoldSettings) error
}

// HoldBufferWriter updates the margin of players already holding a division.
type HoldBufferWriter interface {
	ApplyDivisionBuffer(ctx context.Context, buffer int16) error
}
