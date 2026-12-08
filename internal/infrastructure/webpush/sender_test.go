package webpush_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"table-tennis-backend/internal/domain/notification"
	"table-tennis-backend/internal/infrastructure/webpush"

	lib "github.com/SherClockHolmes/webpush-go"
)

func TestSend(t *testing.T) {
	private, public, err := lib.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	status := http.StatusCreated
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer server.Close()
	// A browser's keys: any valid P-256 point and a 16-byte secret.
	sub := notification.PushSubscription{Endpoint: server.URL, P256dh: public, Auth: "MDEyMzQ1Njc4OWFiY2RlZg"}
	sender := webpush.NewSender(public, private)

	for code, wantGone := range map[int]bool{http.StatusCreated: false, http.StatusGone: true, http.StatusNotFound: true} {
		status = code
		if gone, err := sender.Send(sub, []byte("hola")); err != nil || gone != wantGone {
			t.Errorf("status %d: gone=%v err=%v", code, gone, err)
		}
	}
	sub.P256dh = "not a key"
	if _, err := sender.Send(sub, []byte("hola")); err == nil {
		t.Error("expected an error for a broken subscription")
	}
}
