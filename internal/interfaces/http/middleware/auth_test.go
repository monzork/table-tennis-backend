package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"

	"table-tennis-backend/internal/interfaces/http/middleware"
)

func TestProtectedMiddleware(t *testing.T) {
	store := web.NewSessionStore(web.SessionConfig{})

	app := web.New()

	// Handler to seed session authentication state
	app.Post("/login-session", func(c *web.Ctx) error {
		sess, err := store.Get(c)
		if err != nil {
			return c.SendStatus(web.StatusInternalServerError)
		}
		sess.Set("authenticated", true)
		if err := sess.Save(); err != nil {
			return c.SendStatus(web.StatusInternalServerError)
		}
		return c.SendString("logged in")
	})

	app.Post("/login-session-false", func(c *web.Ctx) error {
		sess, err := store.Get(c)
		if err != nil {
			return c.SendStatus(web.StatusInternalServerError)
		}
		sess.Set("authenticated", false)
		if err := sess.Save(); err != nil {
			return c.SendStatus(web.StatusInternalServerError)
		}
		return c.SendString("logged in false")
	})

	protected := app.Group("/protected", middleware.Protected(store))
	protected.Get("/dashboard", func(c *web.Ctx) error {
		return c.SendString("dashboard content")
	})

	t.Run("Unauthenticated request redirects to login", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/protected/dashboard", nil)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusFound {
			t.Errorf("expected status %d, got %d", http.StatusFound, resp.StatusCode)
		}
		if loc := resp.Header.Get("Location"); loc != "/admin/login" {
			t.Errorf("expected Location header '/admin/login', got %q", loc)
		}
	})

	t.Run("Unauthenticated HX-Request returns 401 with HX-Redirect header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/protected/dashboard", nil)
		req.Header.Set("HX-Request", "true")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("expected status %d, got %d", http.StatusUnauthorized, resp.StatusCode)
		}
		if hxRedir := resp.Header.Get("HX-Redirect"); hxRedir != "/admin/login" {
			t.Errorf("expected HX-Redirect header '/admin/login', got %q", hxRedir)
		}
	})

	t.Run("Authenticated session allows request", func(t *testing.T) {
		// First perform login request to acquire session cookie
		reqLogin := httptest.NewRequest(http.MethodPost, "/login-session", nil)
		respLogin, err := app.Test(reqLogin)
		if err != nil {
			t.Fatalf("login failed: %v", err)
		}

		cookies := respLogin.Header.Values("Set-Cookie")
		if len(cookies) == 0 {
			t.Fatal("expected Set-Cookie header from session store")
		}

		// Subsequent protected request with cookie
		reqProtected := httptest.NewRequest(http.MethodGet, "/protected/dashboard", nil)
		for _, cookie := range cookies {
			reqProtected.Header.Add("Cookie", cookie)
		}

		respProtected, err := app.Test(reqProtected)
		if err != nil {
			t.Fatalf("protected request failed: %v", err)
		}

		if respProtected.StatusCode != http.StatusOK {
			t.Errorf("expected status %d, got %d", http.StatusOK, respProtected.StatusCode)
		}
	})

	t.Run("Session authenticated flag set to false is unauthorized", func(t *testing.T) {
		reqLogin := httptest.NewRequest(http.MethodPost, "/login-session-false", nil)
		respLogin, err := app.Test(reqLogin)
		if err != nil {
			t.Fatalf("login failed: %v", err)
		}

		cookies := respLogin.Header.Values("Set-Cookie")

		reqProtected := httptest.NewRequest(http.MethodGet, "/protected/dashboard", nil)
		for _, cookie := range cookies {
			reqProtected.Header.Add("Cookie", cookie)
		}

		respProtected, err := app.Test(reqProtected)
		if err != nil {
			t.Fatalf("protected request failed: %v", err)
		}

		if respProtected.StatusCode != http.StatusFound {
			t.Errorf("expected status %d, got %d", http.StatusFound, respProtected.StatusCode)
		}
	})
}

func TestProtectedVerified(t *testing.T) {
	store := web.NewSessionStore(web.SessionConfig{})
	hash := "hash-1"
	app := web.New()
	app.Post("/login", func(c *web.Ctx) error {
		sess, _ := store.Get(c)
		sess.Set("authenticated", true)
		sess.Set("admin_username", "admin")
		if c.Query("pwv") != "none" {
			sess.Set("admin_pwv", middleware.PasswordVersion("hash-1"))
		}
		return sess.Save()
	})
	lookup := func(_ context.Context, name string) (string, error) {
		if name != "admin" {
			return "", errors.New("gone")
		}
		return hash, nil
	}
	app.Get("/p", middleware.ProtectedVerified(store, lookup), func(c *web.Ctx) error { return c.SendString("ok") })

	login := func(q string) *http.Cookie {
		resp, _ := app.Test(httptest.NewRequest(http.MethodPost, "/login"+q, nil))
		return resp.Cookies()[0]
	}
	get := func(ck *http.Cookie) int {
		req := httptest.NewRequest(http.MethodGet, "/p", nil)
		req.AddCookie(ck)
		resp, _ := app.Test(req)
		return resp.StatusCode
	}
	ck := login("")
	if got := get(ck); got != http.StatusOK {
		t.Fatalf("valid session: %d", got)
	}
	hash = "hash-2" // password changed
	if got := get(ck); got != http.StatusFound {
		t.Errorf("after password change: %d", got)
	}
	hash = "hash-1"
	if got := get(ck); got != http.StatusFound {
		t.Errorf("destroyed session came back: %d", got)
	}
	if got := get(login("?pwv=none")); got != http.StatusFound {
		t.Errorf("session without version: %d", got)
	}
}

func TestSharedSecret(t *testing.T) {
	for _, tc := range []struct {
		secret, hdr, val string
		want             int
	}{
		{"s", "X-Health-Token", "s", 200},
		{"s", "Authorization", "Bearer s", 200},
		{"s", "X-Health-Token", "bad", 403},
		{"s", "", "", 403},
		{"", "", "", 403},
		{"", "X-Health-Token", "", 403},
	} {
		app := web.New()
		app.Get("/", middleware.SharedSecret(tc.secret), func(c *web.Ctx) error { return c.SendString("ok") })
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if tc.hdr != "" {
			req.Header.Set(tc.hdr, tc.val)
		}
		if resp, _ := app.Test(req); resp.StatusCode != tc.want {
			t.Errorf("%+v: %d", tc, resp.StatusCode)
		}
	}
}
