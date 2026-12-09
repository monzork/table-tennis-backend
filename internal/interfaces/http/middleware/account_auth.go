package middleware

import (
	"table-tennis-backend/internal/interfaces/http/web"
)

// AccountProtected checks the session for a guardian-account login,
// structurally independent of the admin session key. This is what
// guarantees "accounts can't reach /admin/*" (and vice versa) rather than a
// route-level blocklist: an admin session never satisfies this guard, and an
// account session never satisfies middleware.Protected.
func AccountProtected(store *web.SessionStore) web.Handler {
	return func(c *web.Ctx) error {
		handleUnauthorized := func() error {
			if c.Get("HX-Request") == "true" {
				c.Set("HX-Redirect", "/account/login")
				return c.SendStatus(web.StatusUnauthorized)
			}
			return c.Redirect("/account/login")
		}

		sess, err := store.Get(c)
		if err != nil {
			return handleUnauthorized()
		}

		auth := sess.Get("account_authenticated")
		if auth == nil || !auth.(bool) {
			return handleUnauthorized()
		}

		accountID := sess.Get("account_id")
		if accountID == nil || accountID.(string) == "" {
			return handleUnauthorized()
		}
		c.Locals("AccountID", accountID.(string))

		return c.Next()
	}
}
