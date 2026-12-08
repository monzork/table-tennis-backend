package middleware

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

// RateLimit allows each client perMinute requests a minute.
func RateLimit(perMinute int) fiber.Handler {
	return limiter.New(limiter.Config{
		Max:          perMinute,
		Expiration:   time.Minute,
		KeyGenerator: clientIP,
	})
}

// clientIP is the visitor's address: behind the hosting proxy c.IP() is the
// proxy, which would make one limit shared by everybody.
// ponytail: the first X-Forwarded-For entry can be faked, which only lets an
// abuser skip the limit; trust a proxy list if that ever happens.
func clientIP(c *fiber.Ctx) string {
	if first, _, _ := strings.Cut(c.Get(fiber.HeaderXForwardedFor), ","); first != "" {
		return strings.Clone(strings.TrimSpace(first))
	}
	return c.IP()
}
