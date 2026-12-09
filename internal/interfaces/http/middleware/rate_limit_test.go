package middleware

import (
	"net/http/httptest"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"
)

func TestRateLimitIsPerClient(t *testing.T) {
	app := web.New()
	app.Post("/x", RateLimit(2), func(c *web.Ctx) error { return nil })
	status := func(ip string) int {
		req := httptest.NewRequest("POST", "/x", nil)
		if ip != "" {
			req.Header.Set(web.HeaderXForwardedFor, ip+", 10.0.0.1")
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
