package main

import (
	"errors"
	"os"
	"strconv"
)

// Config holds all application configuration loaded from environment variables.
type Config struct {
	// Database
	DatabaseURL string
	DBPath      string

	// Server
	Port string

	// Session

	// Admin seed credentials (used when no admin exists yet)
	AdminUsername string
	AdminPassword string

	// Push Notifications
	VAPIDPublicKey  string
	VAPIDPrivateKey string

	// Google OAuth (guardian account login)
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string

	// Supabase Storage (player ID card photo uploads)
	SupabaseURL    string
	SupabaseKey    string
	SupabaseBucket string
}

// LoadConfig reads configuration from environment variables and applies defaults.
func LoadConfig() (Config, error) {
	cfg := Config{
		DatabaseURL:     os.Getenv("DATABASE_URL"),
		DBPath:          getEnvOrDefault("DB_PATH", "table_tennis.db"),
		Port:            getEnvOrDefault("PORT", "8080"),
		AdminUsername:   getEnvOrDefault("ADMIN_USERNAME", "admin"),
		AdminPassword:   os.Getenv("ADMIN_PASSWORD"),
		VAPIDPublicKey:  os.Getenv("VAPID_PUBLIC_KEY"),
		VAPIDPrivateKey: os.Getenv("VAPID_PRIVATE_KEY"),

		GoogleClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
		GoogleRedirectURL:  getEnvOrDefault("GOOGLE_REDIRECT_URL", "http://localhost:8080/account/google/callback"),

		SupabaseURL:    os.Getenv("SUPABASE_URL"),
		SupabaseKey:    os.Getenv("SUPABASE_SERVICE_ROLE_KEY"),
		SupabaseBucket: getEnvOrDefault("SUPABASE_STORAGE_BUCKET", "player-ids"),
	}

	// The well-known "password" is only ever used when a developer asks for it
	// explicitly with DEV_DEFAULT_ADMIN=true and there is no production database.
	if cfg.AdminPassword == "" && cfg.DatabaseURL == "" {
		if !envBool("DEV_DEFAULT_ADMIN", false) {
			return cfg, errors.New("ADMIN_PASSWORD is not set: set it, or set DEV_DEFAULT_ADMIN=true for local development (admin password becomes \"password\")")
		}
		cfg.AdminPassword = "password"
	}

	return cfg, nil
}

// isProduction is true when the app runs against a real database or ENV=production.
func isProduction() bool {
	return os.Getenv("DATABASE_URL") != "" || os.Getenv("ENV") == "production"
}

// corsOrigins is the comma-separated CORS_ORIGIN list. Production must set it
// explicitly; the localhost default is for development only.
func corsOrigins(production bool) (string, error) {
	if v := os.Getenv("CORS_ORIGIN"); v != "" {
		return v, nil
	}
	if production {
		return "", errors.New("CORS_ORIGIN must be set in production")
	}
	return "http://localhost:3000, http://127.0.0.1:3000, http://localhost:8080", nil
}

// envBool reads a boolean environment variable, falling back to def when it is
// unset or not a boolean.
func envBool(name string, def bool) bool {
	if v, err := strconv.ParseBool(os.Getenv(name)); err == nil {
		return v
	}
	return def
}

func getEnvOrDefault(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}
