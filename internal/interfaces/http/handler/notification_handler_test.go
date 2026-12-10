package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	webpushInfra "table-tennis-backend/internal/infrastructure/webpush"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"

	appNotification "table-tennis-backend/internal/application/notification"
	"table-tennis-backend/internal/domain/notification"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
	"table-tennis-backend/internal/interfaces/http/handler"
)

type mockPushRepo struct {
	saveErr   error
	getAllErr error
	subs      []*notification.PushSubscription
}

func (m *mockPushRepo) Save(_ context.Context, sub *notification.PushSubscription) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.subs = append(m.subs, sub)
	return nil
}

func (m *mockPushRepo) GetAll(_ context.Context) ([]*notification.PushSubscription, error) {
	if m.getAllErr != nil {
		return nil, m.getAllErr
	}
	return m.subs, nil
}

func (m *mockPushRepo) DeleteByEndpoint(_ context.Context, endpoint string) error {
	return nil
}

func TestNotificationHandler_GetVAPIDPublicKey(t *testing.T) {
	vapidKey := "test-vapid-public-key-12345"
	mockRepo := &mockPushRepo{}
	broadcastUC := appNotification.NewBroadcastPushNotificationUseCase(mockRepo, webpushInfra.NewSender(vapidKey, "test-private-key"))
	h := handler.NewNotificationHandler(mockRepo, vapidKey, broadcastUC)

	if got := h.GetVAPIDPublicKey(); got != vapidKey {
		t.Errorf("expected VAPID public key %q, got %q", vapidKey, got)
	}
}

func TestNotificationHandler_Subscribe(t *testing.T) {
	db, err := SetupTestDB()
	if err != nil {
		t.Fatalf("failed to setup test db: %v", err)
	}
	repo := bunRepo.NewPushSubscriptionRepository(db)
	broadcastUC := appNotification.NewBroadcastPushNotificationUseCase(repo, webpushInfra.NewSender("pubkey", "privkey"))
	h := handler.NewNotificationHandler(repo, "pubkey", broadcastUC)

	app := web.New()
	app.Post("/api/subscribe", h.Subscribe)

	t.Run("Valid subscription request", func(t *testing.T) {
		payload := map[string]interface{}{
			"endpoint": "https://fcm.googleapis.com/sub/123",
			"keys": map[string]string{
				"p256dh": "key_p256dh_sample",
				"auth":   "key_auth_sample",
			},
		}
		body, _ := json.Marshal(payload)

		req := httptest.NewRequest(http.MethodPost, "/api/subscribe", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "TestBrowser/1.0")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode)
		}

		// Verify saved in DB
		subs, err := repo.GetAll(context.Background())
		if err != nil {
			t.Fatalf("failed to get subs: %v", err)
		}
		if len(subs) != 1 {
			t.Fatalf("expected 1 subscription in repo, got %d", len(subs))
		}
		if subs[0].Endpoint != "https://fcm.googleapis.com/sub/123" {
			t.Errorf("unexpected endpoint %q", subs[0].Endpoint)
		}
		if subs[0].UserAgent != "TestBrowser/1.0" {
			t.Errorf("unexpected User-Agent %q", subs[0].UserAgent)
		}
	})

	t.Run("Endpoint outside the push services is rejected", func(t *testing.T) {
		body := []byte(`{"endpoint":"https://169.254.169.254/latest/meta-data","keys":{"p256dh":"p","auth":"a"}}`)
		req := httptest.NewRequest(http.MethodPost, "/api/subscribe", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", resp.StatusCode)
		}
	})

	t.Run("Invalid JSON request body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/subscribe", bytes.NewReader([]byte("invalid json")))
		req.Header.Set("Content-Type", "application/json")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", resp.StatusCode)
		}
	})

	t.Run("Repository error returns 500", func(t *testing.T) {
		errRepo := &mockPushRepo{saveErr: errors.New("db save error")}
		errHandler := handler.NewNotificationHandler(errRepo, "pubkey", broadcastUC)

		errApp := web.New()
		errApp.Post("/api/subscribe", errHandler.Subscribe)

		payload := map[string]interface{}{
			"endpoint": "https://fcm.googleapis.com/sub/err",
			"keys": map[string]string{
				"p256dh": "p",
				"auth":   "a",
			},
		}
		body, _ := json.Marshal(payload)

		req := httptest.NewRequest(http.MethodPost, "/api/subscribe", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")

		resp, err := errApp.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusInternalServerError {
			t.Errorf("expected status 500, got %d", resp.StatusCode)
		}
	})
}

func TestNotificationHandler_Broadcast(t *testing.T) {
	mockRepo := &mockPushRepo{}
	broadcastUC := appNotification.NewBroadcastPushNotificationUseCase(mockRepo, webpushInfra.NewSender("pubkey", "privkey"))
	h := handler.NewNotificationHandler(mockRepo, "pubkey", broadcastUC)

	app := web.New()
	app.Post("/api/broadcast", h.Broadcast)

	t.Run("Valid broadcast message", func(t *testing.T) {
		msg := appNotification.PushMessage{
			Title: "Match Starting",
			Body:  "Table 1 is ready",
			URL:   "/matches/1",
		}
		body, _ := json.Marshal(msg)

		req := httptest.NewRequest(http.MethodPost, "/api/broadcast", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode)
		}
	})

	t.Run("Invalid broadcast JSON", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/broadcast", bytes.NewReader([]byte("{invalid")))
		req.Header.Set("Content-Type", "application/json")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", resp.StatusCode)
		}
	})

	t.Run("Broadcast use case error returns 500", func(t *testing.T) {
		errRepo := &mockPushRepo{getAllErr: errors.New("db read error")}
		errUC := appNotification.NewBroadcastPushNotificationUseCase(errRepo, webpushInfra.NewSender("pubkey", "privkey"))
		errHandler := handler.NewNotificationHandler(errRepo, "pubkey", errUC)

		errApp := web.New()
		errApp.Post("/api/broadcast", errHandler.Broadcast)

		msg := appNotification.PushMessage{Title: "T", Body: "B"}
		body, _ := json.Marshal(msg)

		req := httptest.NewRequest(http.MethodPost, "/api/broadcast", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")

		resp, err := errApp.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusInternalServerError {
			t.Errorf("expected status 500, got %d", resp.StatusCode)
		}
	})
}

// The dashboard's test button posts nothing and reads a toast out of HX-Trigger.
func TestNotificationHandler_TestBroadcast(t *testing.T) {
	try := func(repo *mockPushRepo) *http.Response {
		t.Helper()
		uc := appNotification.NewBroadcastPushNotificationUseCase(repo, webpushInfra.NewSender("pubkey", "privkey"))
		app := web.New()
		app.Post("/admin/notifications/test", handler.NewNotificationHandler(repo, "pubkey", uc).TestBroadcast)
		resp, err := app.Test(httptest.NewRequest(http.MethodPost, "/admin/notifications/test", nil))
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	ok := try(&mockPushRepo{})
	if ok.StatusCode != http.StatusOK || !strings.Contains(ok.Header.Get("HX-Trigger"), `"type": "success"`) {
		t.Errorf("sent: %d %q", ok.StatusCode, ok.Header.Get("HX-Trigger"))
	}
	bad := try(&mockPushRepo{getAllErr: errors.New("db read error")})
	if bad.StatusCode != http.StatusInternalServerError || !strings.Contains(bad.Header.Get("HX-Trigger"), "db read error") {
		t.Errorf("failed: %d %q", bad.StatusCode, bad.Header.Get("HX-Trigger"))
	}
}
