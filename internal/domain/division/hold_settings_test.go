package division

import (
	"errors"
	"testing"
)

func TestHoldSettings_Validate(t *testing.T) {
	if err := DefaultHoldSettings().Validate(); err != nil {
		t.Errorf("defaults must be valid: %v", err)
	}
	if err := (HoldSettings{RelegationBuffer: 5000}).Validate(); !errors.Is(err, ErrInvalidHoldSettings) {
		t.Errorf("expected rejection, got %v", err)
	}
}
