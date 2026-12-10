package notification

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	domain "table-tennis-backend/internal/domain/notification"
)

type BroadcastPushNotificationUseCase struct {
	repo   domain.PushSubscriptionRepository
	sender domain.Sender
}

func NewBroadcastPushNotificationUseCase(repo domain.PushSubscriptionRepository, sender domain.Sender) *BroadcastPushNotificationUseCase {
	return &BroadcastPushNotificationUseCase{repo: repo, sender: sender}
}

type PushMessage struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
}

func (uc *BroadcastPushNotificationUseCase) Execute(ctx context.Context, message PushMessage) error {
	subs, err := uc.repo.GetAll(ctx)
	if err != nil {
		return err
	}

	payload, err := json.Marshal(message)
	if err != nil {
		return err
	}

	// Each send is a request to the browser vendor: do several at once so a
	// slow one does not hold up everyone behind it.
	var wg sync.WaitGroup
	slots := make(chan struct{}, 10)
	for _, sub := range subs {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			gone, err := uc.sender.Send(*sub, payload)
			if err != nil {
				slog.Error("Failed to send push notification", "endpoint", sub.Endpoint, "err", err)
			} else if gone {
				// Best-effort cleanup: an expired endpoint that survives is
				// pruned on the next broadcast.
				if derr := uc.repo.DeleteByEndpoint(ctx, sub.Endpoint); derr != nil {
					slog.Warn("Failed to delete expired push subscription", "endpoint", sub.Endpoint, "err", derr)
				}
			}
		}()
	}
	wg.Wait()

	return nil
}
