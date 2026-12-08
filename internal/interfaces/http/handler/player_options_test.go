package handler_test

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlayerOptionsNeedAnAdmin(t *testing.T) {
	app, _, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	post := func(path, body string, cookie string) string {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Cookie", cookie)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		if cookie == "" && len(resp.Cookies()) > 0 {
			return resp.Cookies()[0].Name + "=" + resp.Cookies()[0].Value
		}
		return ""
	}
	get := func(cookie string) (int, string) {
		req := httptest.NewRequest("GET", "/admin/players/options", nil)
		req.Header.Set("Cookie", cookie)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if code, body := get(""); code == 200 && strings.Contains(body, "<option") {
		t.Error("player list served without signing in")
	}
	cookie := post("/admin/login", "username=admin&password=password", "")
	post("/players", "firstName=Olga&lastName=Option&gender=F&country=NIC&birthdate=1999-01-01", cookie)
	if code, body := get(cookie); code != 200 || !strings.Contains(body, "Olga Option") {
		t.Error(code, body)
	}
}
