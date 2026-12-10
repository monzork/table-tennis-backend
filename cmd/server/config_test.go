package main

import "testing"

func TestLoadConfig_NoDefaultAdminPassword(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("ADMIN_PASSWORD", "")
	t.Setenv("DEV_DEFAULT_ADMIN", "")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("expected an error without ADMIN_PASSWORD")
	}
	t.Setenv("DEV_DEFAULT_ADMIN", "true")
	if cfg, err := LoadConfig(); err != nil || cfg.AdminPassword != "password" {
		t.Fatalf("dev flag: %v %q", err, cfg.AdminPassword)
	}
	t.Setenv("DEV_DEFAULT_ADMIN", "")
	t.Setenv("ADMIN_PASSWORD", "s3cret")
	if cfg, err := LoadConfig(); err != nil || cfg.AdminPassword != "s3cret" {
		t.Fatalf("explicit password: %v", err)
	}
	// With a production database a missing password is not fatal (admin may exist).
	t.Setenv("ADMIN_PASSWORD", "")
	t.Setenv("DATABASE_URL", "postgres://x")
	if cfg, err := LoadConfig(); err != nil || cfg.AdminPassword != "" {
		t.Fatalf("production: %v", err)
	}
}

func TestCorsOrigins(t *testing.T) {
	t.Setenv("CORS_ORIGIN", "")
	if _, err := corsOrigins(true); err == nil {
		t.Error("production without CORS_ORIGIN must fail")
	}
	if v, err := corsOrigins(false); err != nil || v == "" {
		t.Errorf("dev default: %q %v", v, err)
	}
	t.Setenv("CORS_ORIGIN", "https://a.example")
	if v, err := corsOrigins(true); err != nil || v != "https://a.example" {
		t.Errorf("explicit: %q %v", v, err)
	}
}

func TestIsProduction(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("ENV", "")
	if isProduction() {
		t.Error("not production")
	}
	t.Setenv("ENV", "production")
	if !isProduction() {
		t.Error("production")
	}
}

func TestLoginUserKey(t *testing.T) {
	if loginUserKey(" Admin ", "1.1.1.1") != loginUserKey("admin", "1.1.1.1") {
		t.Error("same user and ip must share a bucket")
	}
	if loginUserKey("admin", "1.1.1.1") == loginUserKey("admin", "2.2.2.2") {
		t.Error("another address must not share the bucket (lockout)")
	}
}
