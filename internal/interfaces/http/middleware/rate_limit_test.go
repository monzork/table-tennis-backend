package middleware

import (
	"net/http/httptest"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"
)

func TestRateLimitIsPerClient(t *testing.T) {
	web.SetTrustProxy(true)
	t.Cleanup(func() { web.SetTrustProxy(false) })
	app := web.New()
	app.Post("/x", RateLimit(2), func(c *web.Ctx) error { return nil })
	status := func(ip string) int {
		req := httptest.NewRequest("POST", "/x", nil)
		if ip != "" {
			req.Header.Set(web.HeaderXForwardedFor, "6.6.6.6, "+ip)
		}
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	for i, want := range []int{200, 200, 429} {
		if got := status("1.1.1.1"); got != want {
			t.Fatalf("request %d: got %d, want %d", i+1, got, want)
		}
	}
	if got := status("2.2.2.2"); got != 200 {
		t.Errorf("another phone must have its own limit, got %d", got)
	}
	if got := status(""); got != 200 {
		t.Errorf("no proxy header: got %d", got)
	}
}

func TestRateLimitIgnoresSpoofedHeaderWithoutTrustedProxy(t *testing.T) {
	web.SetTrustProxy(false)
	app := web.New()
	app.Post("/x", RateLimit(1), func(c *web.Ctx) error { return nil })
	for i, want := range []int{200, 429} {
		req := httptest.NewRequest("POST", "/x", nil)
		req.Header.Set(web.HeaderXForwardedFor, "7.7.7."+string(rune('1'+i)))
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Fatalf("request %d: got %d, want %d", i+1, resp.StatusCode, want)
		}
	}
}

func TestRateLimitByKeysOnExtra(t *testing.T) {
	app := web.New()
	app.Post("/x/:id", RateLimitBy(1, func(c *web.Ctx) string { return c.Path() }), func(c *web.Ctx) error { return nil })
	for path, want := range map[string]int{"/x/a": 200, "/x/b": 200} {
		resp, err := app.Test(httptest.NewRequest("POST", path, nil))
		if err != nil || resp.StatusCode != want {
			t.Fatalf("%s: %v %v", path, resp, err)
		}
	}
	resp, _ := app.Test(httptest.NewRequest("POST", "/x/a", nil))
	if resp.StatusCode != 429 {
		t.Errorf("same match twice: got %d", resp.StatusCode)
	}
}
