package middleware_test

import (
	"net/http/httptest"
	"testing"

	"table-tennis-backend/internal/interfaces/http/middleware"

	"github.com/gofiber/fiber/v2"
)

func TestSameOrigin(t *testing.T) {
	app := fiber.New()
	app.Use(middleware.SameOrigin("https://trusted.test", "not an origin"))
	app.All("/", func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusOK) })

	for _, tc := range []struct {
		method, site, origin string
		want                 int
	}{
		{"POST", "same-origin", "", 200},
		{"POST", "cross-site", "https://evil.test", 403},
		{"POST", "", "https://evil.test", 403},
		{"POST", "", "http://example.com", 200}, // Origin matches Host
		{"POST", "cross-site", "https://trusted.test", 200},
		{"POST", "", "", 200}, // not a browser
		{"GET", "cross-site", "https://evil.test", 200},
	} {
		req := httptest.NewRequest(tc.method, "/", nil)
		if tc.site != "" {
			req.Header.Set("Sec-Fetch-Site", tc.site)
		}
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != tc.want {
			t.Errorf("%+v: got %d", tc, resp.StatusCode)
		}
	}
}
