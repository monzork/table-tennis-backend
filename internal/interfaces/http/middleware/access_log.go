package middleware

import (
	"errors"
	"log/slog"
	"strings"
	"time"

	"table-tennis-backend/internal/interfaces/http/web"

	"github.com/google/uuid"
)

// AccessLog gives every request an ID (sent back as X-Request-ID) and logs its
// method, path, status and duration, so a user's error report can be found in
// the logs. Static files and the health check would only be noise. Put it
// outside Recover so a panic is logged as the 500 it becomes.
func AccessLog() web.Handler {
	return func(c *web.Ctx) error {
		path := c.Path()
		if path == "/health" || strings.HasPrefix(path, "/static/") {
			return c.Next()
		}
		id := uuid.NewString()
		c.Set("X-Request-ID", id)
		start := time.Now()
		err := c.Next()

		status := c.StatusCode()
		if err != nil {
			status = web.StatusInternalServerError
			var httpErr *web.Error
			if errors.As(err, &httpErr) {
				status = httpErr.Code
			}
		}
		slog.Info("request", "id", id, "method", c.Method(), "path", path, "status", status, "ip", c.IP(), "ms", time.Since(start).Milliseconds())
		return err
	}
}
