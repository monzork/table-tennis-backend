package handler_test

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

// Renders the real partial through the app: load the form, save, load again.
func TestDivisionProtectionForm_RoundTrip(t *testing.T) {
	app, _, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	login := httptest.NewRequest("POST", "/admin/login", strings.NewReader("username=admin&password=password"))
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := app.Test(login)
	if err != nil {
		t.Fatal(err)
	}
	cookie := strings.Split(resp.Header.Get("Set-Cookie"), ";")[0]

	call := func(method, body string) string {
		req := httptest.NewRequest(method, "/divisions/protection", strings.NewReader(body))
		req.Header.Set("Cookie", cookie)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := app.Test(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %v %v", method, res.StatusCode, err)
		}
		html, _ := io.ReadAll(res.Body)
		return string(html)
	}

	if html := call("GET", ""); !strings.Contains(html, `value="40"`) {
		t.Errorf("expected the default margin in the form, got %s", html)
	}
	call("POST", "protection_tournaments=3&relegation_buffer=55")
	if html := call("GET", ""); !strings.Contains(html, `value="55"`) || !strings.Contains(html, `value="3"`) {
		t.Errorf("expected the saved values, got %s", html)
	}
}
