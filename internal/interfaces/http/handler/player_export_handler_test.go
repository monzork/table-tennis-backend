package handler_test

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlayerExport_AdminDownloadsWorkbook(t *testing.T) {
	app, _, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	anonymous, err := app.Test(httptest.NewRequest("GET", "/admin/players/export", nil))
	if err != nil || anonymous.StatusCode != 302 {
		t.Fatalf("expected a login redirect, got %v %v", anonymous.StatusCode, err)
	}

	login := httptest.NewRequest("POST", "/admin/login", strings.NewReader("username=admin&password=password"))
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := app.Test(login)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/admin/players/export", nil)
	req.Header.Set("Cookie", strings.Split(resp.Header.Get("Set-Cookie"), ";")[0])
	res, err := app.Test(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("download: %v %v", res.StatusCode, err)
	}
	body, _ := io.ReadAll(res.Body)
	if !strings.HasPrefix(string(body), "PK") || !strings.Contains(res.Header.Get("Content-Disposition"), ".xlsx") {
		t.Errorf("expected an xlsx attachment, got %q", res.Header.Get("Content-Disposition"))
	}
}
