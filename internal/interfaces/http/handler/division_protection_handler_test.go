package handler_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"

	application "table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/interfaces/http/handler"
)

type memoryHoldSettings struct{ s division.HoldSettings }

func (m *memoryHoldSettings) GetHoldSettings(context.Context) (division.HoldSettings, error) {
	return m.s, nil
}

func (m *memoryHoldSettings) SaveHoldSettings(_ context.Context, s division.HoldSettings) error {
	m.s = s
	return nil
}

func (m *memoryHoldSettings) ApplyDivisionBuffer(context.Context, int16) error { return nil }

type noTx struct{}

func (noTx) RunInTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func TestDivisionHandler_SaveProtection(t *testing.T) {
	store := &memoryHoldSettings{s: division.DefaultHoldSettings()}
	app := web.New()
	app.Post("/divisions/protection", handler.NewDivisionHandler(nil).WithHoldSettings(application.NewHoldSettingsUseCase(store, store, noTx{})).SaveProtection)

	for _, bad := range []string{"protection_tournaments=-1&relegation_buffer=40", "protection_tournaments=2&relegation_buffer=abc", "protection_tournaments=2&relegation_buffer=5000", ""} {
		req := httptest.NewRequest("POST", "/divisions/protection", strings.NewReader(bad))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := app.Test(req)
		if err != nil || resp.StatusCode != 400 {
			t.Errorf("%q: expected 400, got %v %v", bad, resp.StatusCode, err)
		}
	}
	if store.s != division.DefaultHoldSettings() {
		t.Errorf("rejected input must not be saved, got %+v", store.s)
	}
}
