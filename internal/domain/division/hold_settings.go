package division

import "context"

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
	// SaveHoldSettings also applies the buffer to players already holding a
	// division.
	SaveHoldSettings(ctx context.Context, s HoldSettings) error
}
