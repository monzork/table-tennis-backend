package middleware

import (
	"table-tennis-backend/internal/interfaces/http/web"
)

// Protected checks the session to see if the user is authenticated.
func Protected(store *web.SessionStore) web.Handler {
	return func(c *web.Ctx) error {
		handleUnauthorized := func() error {
			if c.Get("HX-Request") == "true" {
				c.Set("HX-Redirect", "/admin/login")
				return c.SendStatus(web.StatusUnauthorized)
			}
			return c.Redirect("/admin/login")
		}

		sess, err := store.Get(c)
		if err != nil {
			return handleUnauthorized()
		}

		auth := sess.Get("authenticated")
		if auth == nil || !auth.(bool) {
			return handleUnauthorized()
		}

		// User is authenticated, proceed
		if name, ok := sess.Get("admin_username").(string); ok {
			c.Locals("AdminUsername", name)
		}
		return c.Next()
	}
}
