package middleware

import (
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

// RateLimitBy is RateLimit with the key extended by extra (e.g. a match id), so
// one busy match does not use up a client's allowance for all the others.
func RateLimitBy(perMinute int, extra func(*web.Ctx) string) web.Handler {
	return web.Limiter(web.LimiterConfig{
		Max:        perMinute,
		Expiration: time.Minute,
		KeyGenerator: func(c *web.Ctx) string {
			return clientIP(c) + "|" + extra(c)
		},
	})
}

// clientIP is the visitor's address. Ctx.IP already honours the trusted-proxy
// setting, so a spoofed X-Forwarded-For cannot dodge the limit.
func clientIP(c *web.Ctx) string { return c.IP() }
