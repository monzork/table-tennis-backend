package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"

	"golang.org/x/crypto/bcrypt"
)

func TestAuthHandler_LoginRotatesSessionAndUpgradesWeakHash(t *testing.T) {
	testHashCost = bcrypt.DefaultCost // the app must want a stronger hash than the planted weak one
	t.Cleanup(func() { testHashCost = bcrypt.MinCost })
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	repo := bunRepo.NewAdminRepository(db)
	ctx := context.Background()

	admin, err := repo.GetByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("load admin: %v", err)
	}
	weak, err := bcrypt.GenerateFromPassword([]byte("password"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	admin.PasswordHash = string(weak)
	if err := repo.Save(ctx, admin); err != nil {
		t.Fatalf("save: %v", err)
	}

	// The database is shared by every test in this process, so leave the admin
	// with a cheap hash again: later logins would otherwise pay for the upgrade.
	t.Cleanup(func() {
		cheap, _ := bcrypt.GenerateFromPassword([]byte("password"), bcrypt.MinCost)
		if a, err := repo.GetByUsername(ctx, "admin"); err == nil {
			a.PasswordHash = string(cheap)
			_ = repo.Save(ctx, a)
		}
	})

	login := func(cookie *http.Cookie) *http.Cookie {
		t.Helper()
		form := url.Values{"username": {"admin"}, "password": {"password"}}
		req := httptest.NewRequest("POST", "/admin/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		if resp.StatusCode != 302 {
			t.Fatalf("expected 302, got %d", resp.StatusCode)
		}
		for _, c := range resp.Cookies() {
			if c.Name == "session_id" {
				return c
			}
		}
		t.Fatal("no session cookie returned")
		return nil
	}

	planted := &http.Cookie{Name: "session_id", Value: "attacker-chosen-id"}
	if got := login(planted); got.Value == planted.Value {
		t.Error("login kept the session ID supplied by the client")
	}

	upgraded, err := repo.GetByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("reload admin: %v", err)
	}
	cost, err := bcrypt.Cost([]byte(upgraded.PasswordHash))
	if err != nil || cost < bcrypt.DefaultCost {
		t.Errorf("expected hash upgraded to default cost, got %d (%v)", cost, err)
	}
	login(nil) // the upgraded hash still accepts the same password
}
