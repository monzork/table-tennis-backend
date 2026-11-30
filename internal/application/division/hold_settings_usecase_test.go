package division

import (
	"context"
	"errors"
	"testing"

	"table-tennis-backend/internal/domain/division"
)

type holdStore struct {
	saved   division.HoldSettings
	buffer  int16
	saveErr error
}

func (h *holdStore) GetHoldSettings(context.Context) (division.HoldSettings, error) {
	return h.saved, nil
}

func (h *holdStore) SaveHoldSettings(_ context.Context, s division.HoldSettings) error {
	h.saved = s
	return h.saveErr
}

func (h *holdStore) ApplyDivisionBuffer(_ context.Context, buffer int16) error {
	h.buffer = buffer
	return nil
}

type inline struct{}

func (inline) RunInTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func TestHoldSettingsUseCase_Save(t *testing.T) {
	ctx := context.Background()
	store := &holdStore{}
	uc := NewHoldSettingsUseCase(store, store, inline{})

	want := division.HoldSettings{ProtectionTournaments: 3, RelegationBuffer: 55}
	if err := uc.Save(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, _ := uc.Get(ctx); got != want || store.buffer != 55 {
		t.Fatalf("got %+v buffer %d", got, store.buffer)
	}

	for _, bad := range []division.HoldSettings{{ProtectionTournaments: -1}, {ProtectionTournaments: 101}, {RelegationBuffer: -1}, {RelegationBuffer: 1001}} {
		if err := uc.Save(ctx, bad); !errors.Is(err, division.ErrInvalidHoldSettings) {
			t.Errorf("%+v: expected rejection, got %v", bad, err)
		}
	}
	if store.saved != want {
		t.Errorf("rejected settings must not be saved, got %+v", store.saved)
	}

	store.saveErr, store.buffer = errors.New("boom"), 0
	if err := uc.Save(ctx, want); err == nil || store.buffer != 0 {
		t.Errorf("a failed save must stop before touching players: %v, %d", err, store.buffer)
	}
}
