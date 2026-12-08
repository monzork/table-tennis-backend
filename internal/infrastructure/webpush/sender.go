// Package webpush sends browser push messages.
package webpush

import (
	"bytes"
	"net/http"
	"time"

	"table-tennis-backend/internal/domain/notification"

	lib "github.com/SherClockHolmes/webpush-go"
)

// Sender signs messages with the server's VAPID keys.
type Sender struct {
	publicKey, privateKey string
	client                *http.Client
}

func NewSender(publicKey, privateKey string) Sender {
	return Sender{publicKey, privateKey, &http.Client{Timeout: 10 * time.Second}}
}

func (s Sender) Send(sub notification.PushSubscription, payload []byte) (bool, error) {
	// The library appends to the buffer it is given, and sends run in parallel.
	resp, err := lib.SendNotification(bytes.Clone(payload),
		&lib.Subscription{Endpoint: sub.Endpoint, Keys: lib.Keys{P256dh: sub.P256dh, Auth: sub.Auth}},
		&lib.Options{
			HTTPClient:      s.client,
			Subscriber:      "mailto:admin@table-tennis.local",
			VAPIDPublicKey:  s.publicKey,
			VAPIDPrivateKey: s.privateKey,
			TTL:             30,
		})
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusNotFound, nil
}
