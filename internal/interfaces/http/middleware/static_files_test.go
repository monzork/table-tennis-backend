package middleware

import (
	"net/http"
	"net/http/httptest"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"
)

// cmd/server serves "./static", a relative root, so a regression there would
// 404 every asset while no handler test noticed.
func TestStaticFilesFromRelativeRoot(t *testing.T) {
	t.Chdir("../../../..")
	app := web.New()
	app.Static("/static", "./static")
	resp, err := app.Test(httptest.NewRequest("GET", "/static/js/admin.js", nil), -1)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("got %d, want 200", resp.StatusCode)
	}
}
