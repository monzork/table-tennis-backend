package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// fasthttp 1.82.0 made every file under a relative static root 404, which no
// handler test noticed. cmd/server serves "./static" this way. Keep this passing
// before raising fasthttp.
func TestStaticFilesFromRelativeRoot(t *testing.T) {
	t.Chdir("../../../..")
	app := fiber.New()
	app.Static("/static", "./static")
	resp, err := app.Test(httptest.NewRequest("GET", "/static/js/admin.js", nil), -1)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("got %d, want 200", resp.StatusCode)
	}
}
