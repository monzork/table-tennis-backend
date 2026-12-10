package handler

import (
	"log/slog"
	appNotification "table-tennis-backend/internal/application/notification"
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/notification"
	"table-tennis-backend/internal/interfaces/http/web"
)

type NotificationHandler struct {
	repo        notification.PushSubscriptionRepository
	vapidPubKey string
	broadcastUC *appNotification.BroadcastPushNotificationUseCase
}

func NewNotificationHandler(repo notification.PushSubscriptionRepository, vapidPubKey string, broadcastUC *appNotification.BroadcastPushNotificationUseCase) *NotificationHandler {
	return &NotificationHandler{
		repo:        repo,
		vapidPubKey: vapidPubKey,
		broadcastUC: broadcastUC,
	}
}

func (h *NotificationHandler) GetVAPIDPublicKey() string {
	return h.vapidPubKey
}

func (h *NotificationHandler) Subscribe(c *web.Ctx) error {
	type WebPushSub struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}

	var req WebPushSub
	if err := c.BodyParser(&req); err != nil {
		slog.Error("Failed to parse push subscription", "err", err)
		return c.Status(web.StatusBadRequest).JSON(web.Map{"error": "invalid request"})
	}

	if !notification.ValidEndpoint(req.Endpoint) {
		return c.Status(web.StatusBadRequest).JSON(web.Map{"error": "invalid push endpoint"})
	}

	sub := notification.PushSubscription{
		ID:        idgen.Generate(),
		Endpoint:  req.Endpoint,
		P256dh:    req.Keys.P256dh,
		Auth:      req.Keys.Auth,
		UserAgent: c.Get("User-Agent"),
	}

	if err := h.repo.Save(c.Context(), &sub); err != nil {
		slog.Error("Failed to save push subscription", "err", err)
		return c.Status(web.StatusInternalServerError).JSON(web.Map{"error": "internal error"})
	}

	return c.SendStatus(web.StatusOK)
}

func (h *NotificationHandler) Broadcast(c *web.Ctx) error {
	var msg appNotification.PushMessage
	if err := c.BodyParser(&msg); err != nil {
		return c.Status(web.StatusBadRequest).JSON(web.Map{"error": "invalid message payload"})
	}

	if err := h.broadcastUC.Execute(c.Context(), msg); err != nil {
		slog.Error("Failed to broadcast push notification", "err", err)
		return c.Status(web.StatusInternalServerError).JSON(web.Map{"error": "internal error"})
	}

	return c.SendStatus(web.StatusOK)
}

// TestBroadcast sends the dashboard's fixed test notification and answers with a
// toast, so the button needs no script. POST /admin/notifications/test
func (h *NotificationHandler) TestBroadcast(c *web.Ctx) error {
	err := h.broadcastUC.Execute(c.Context(), appNotification.PushMessage{
		Title: "Test Alert",
		Body:  "Push notifications are working perfectly!",
		URL:   "/events",
	})
	if err != nil {
		slog.Error("Failed to send test push notification", "err", err)
		c.Set("HX-Trigger", toastTrigger(msg(c, "admin.dashboard.push_error_prefix")+err.Error(), "error"))
		return c.SendStatus(web.StatusInternalServerError)
	}
	c.Set("HX-Trigger", toastTrigger(msg(c, "admin.dashboard.push_success"), "success"))
	return c.SendStatus(web.StatusOK)
}
