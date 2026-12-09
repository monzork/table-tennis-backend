package middleware_test

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"table-tennis-backend/internal/interfaces/http/middleware"
	"table-tennis-backend/internal/interfaces/http/web"
)

func TestAccessLog(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	app := web.New()
	app.Use(middleware.AccessLog())
	app.Get("/ok", func(c *web.Ctx) error { return c.SendString("hi") })
	app.Get("/teapot", func(c *web.Ctx) error { return web.NewError(418, "teapot") })
	app.Get("/boom", func(c *web.Ctx) error { return errors.New("db down") })
	app.Get("/health", func(c *web.Ctx) error { return c.SendString("ok") })

	for path, want := range map[string]string{"/ok": "status=200", "/teapot": "status=418", "/boom": "status=500"} {
		logs.Reset()
		resp, err := app.Test(httptest.NewRequest("GET", path, nil))
		if err != nil {
			t.Fatal(err)
		}
		id := resp.Header.Get("X-Request-ID")
		if id == "" || !strings.Contains(logs.String(), want) || !strings.Contains(logs.String(), id) || !strings.Contains(logs.String(), "path="+path) {
			t.Errorf("%s: id=%q log=%q, want %s", path, id, logs.String(), want)
		}
	}

	logs.Reset()
	if _, err := app.Test(httptest.NewRequest("GET", "/health", nil)); err != nil {
		t.Fatal(err)
	}
	if logs.Len() != 0 {
		t.Errorf("the health check is not logged, got %q", logs.String())
	}
}
