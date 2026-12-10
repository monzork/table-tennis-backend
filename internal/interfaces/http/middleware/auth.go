package middleware

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"
)

// AdminLookup returns the stored password hash of an admin, or an error when
// the admin no longer exists.
type AdminLookup func(ctx context.Context, username string) (passwordHash string, err error)

// PasswordVersion identifies a password hash without storing it in the session.
func PasswordVersion(hash string) string {
	sum := sha256.Sum256([]byte(hash))
	return hex.EncodeToString(sum[:8])
}

// Protected checks the session to see if the user is authenticated.
func Protected(store *web.SessionStore) web.Handler { return ProtectedVerified(store, nil) }

// ProtectedVerified is Protected plus, when lookup is set, a check on every
// request that the admin still exists and the password has not changed since
// login (ponytail: one indexed query per admin request; cache briefly if it hurts).
func ProtectedVerified(store *web.SessionStore, lookup AdminLookup) web.Handler {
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

		name, _ := sess.Get("admin_username").(string)
		if lookup != nil {
			hash, err := lookup(c.Context(), name)
			pwv, _ := sess.Get("admin_pwv").(string)
			if err != nil || subtle.ConstantTimeCompare([]byte(pwv), []byte(PasswordVersion(hash))) != 1 {
				_ = sess.Destroy()
				return handleUnauthorized()
			}
		}
		if name != "" {
			c.Locals("AdminUsername", name)
		}
		return c.Next()
	}
}

// SharedSecret lets a request through only when it carries the secret as a
// bearer token or X-Health-Token. An empty secret disables the route.
func SharedSecret(secret string) web.Handler {
	return func(c *web.Ctx) error {
		got := c.Get("X-Health-Token")
		if got == "" {
			got = strings.TrimPrefix(c.Get("Authorization"), "Bearer ")
		}
		if secret == "" || subtle.ConstantTimeCompare([]byte(got), []byte(secret)) != 1 {
			return c.Status(web.StatusForbidden).JSON(web.Map{"status": "forbidden"})
		}
		return c.Next()
	}
}
