package handler

import (
	"net/http/httptest"
	"opentdmni/internal/interfaces/http/web"
	"strings"
	"testing"
)

func TestResultText(t *testing.T) {
	app := web.New()
	app.Get("/", func(c *web.Ctx) error {
		a := resultText(c, "A", "Ana", "Bea", "x")
		b := resultText(c, "B", "Ana", "Bea", "x")
		if !strings.HasPrefix(a, "Ana") || !strings.HasPrefix(b, "Bea") || resultText(c, "", "Ana", "Bea", "x") != "x" {
			t.Errorf("a=%q b=%q", a, b)
		}
		return nil
	})
	if _, err := app.Test(httptest.NewRequest("GET", "/", nil)); err != nil {
		t.Fatal(err)
	}
}
