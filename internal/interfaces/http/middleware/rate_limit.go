package middleware

import (
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"
	"time"
)

// RateLimit allows each client perMinute requests a minute.
func RateLimit(perMinute int) web.Handler {
	return web.Limiter(web.LimiterConfig{
		Max:          perMinute,
		Expiration:   time.Minute,
		KeyGenerator: clientIP,
	})
}

// clientIP is the visitor's address: behind the hosting proxy c.IP() is the
// proxy, which would make one limit shared by everybody.
// ponytail: the first X-Forwarded-For entry can be faked, which only lets an
// abuser skip the limit; trust a proxy list if that ever happens.
func clientIP(c *web.Ctx) string {
	if first, _, _ := strings.Cut(c.Get(web.HeaderXForwardedFor), ","); first != "" {
		return strings.Clone(strings.TrimSpace(first))
	}
	return c.IP()
}
