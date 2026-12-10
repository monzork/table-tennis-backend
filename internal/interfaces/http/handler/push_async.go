package handler

import (
	"context"
	"log/slog"
	"time"

	"table-tennis-backend/internal/application/notification"
)

const (
	pushWorkers = 4
	pushTimeout = 30 * time.Second
)

// pushSlots bounds how many push broadcasts run at once, so a burst of
// finished matches cannot pile up unbounded goroutines.
var pushSlots = make(chan struct{}, pushWorkers)

// sendPushAsync broadcasts msg in the background with a timeout. Push is best
// effort: when every slot is busy the notification is dropped and logged.
func sendPushAsync(uc *notification.BroadcastPushNotificationUseCase, msg notification.PushMessage) {
	select {
	case pushSlots <- struct{}{}:
	default:
		slog.Warn("push broadcast dropped: too many in flight", "title", msg.Title)
		return
	}
	go func() {
		defer func() { <-pushSlots }()
		ctx, cancel := context.WithTimeout(context.Background(), pushTimeout)
		defer cancel()
		if err := uc.Execute(ctx, msg); err != nil {
			slog.Error("push broadcast failed", "err", err)
		}
	}()
}
