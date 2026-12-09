package middleware

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"
)

// SameOrigin applies the standard library's token-less CSRF check: unsafe
// methods are rejected when the browser says another origin sent them.
func SameOrigin(trusted ...string) web.Handler {
	protection := http.NewCrossOriginProtection()
	for _, origin := range trusted {
		if err := protection.AddTrustedOrigin(strings.TrimSpace(origin)); err != nil {
			slog.Warn("Ignoring trusted origin", "origin", origin, "err", err)
		}
	}
	return func(c *web.Ctx) error {
		req := &http.Request{Method: c.Method(), Host: string(c.Request().Host()), URL: &url.URL{}, Header: http.Header{}}
		req.Header.Set("Sec-Fetch-Site", c.Get("Sec-Fetch-Site"))
		req.Header.Set("Origin", c.Get("Origin"))
		if err := protection.Check(req); err != nil {
			return web.NewError(web.StatusForbidden, "Cross-origin request rejected")
		}
		return c.Next()
	}
}
