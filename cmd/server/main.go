package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"table-tennis-backend/internal/interfaces/http/web"
	"time"

	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/infrastructure/identity"
	"table-tennis-backend/internal/infrastructure/persistence/bun"
	"table-tennis-backend/internal/interfaces/http/i18n"
	"table-tennis-backend/internal/interfaces/http/middleware"

	"github.com/joho/godotenv"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	idgen.Register(identity.NewUUIDGenerator())

	// Load .env file (ignored in production where env vars are set directly)
	if err := godotenv.Load(); err != nil {
		slog.Warn("No .env file found or failed to load")
	}

	cfg, err := LoadConfig()
	if err != nil {
		slog.Error("Invalid configuration", "err", err)
		os.Exit(1)
	}

	// In production (DATABASE_URL set or ENV=production) the app sits behind
	// Render's proxy, which appends the real client address to X-Forwarded-For.
	production := isProduction()
	web.SetTrustProxy(envBool("TRUST_PROXY", production))

	bun.Connect()

	// Sessions live in the database so a restart doesn't log everyone out.
	var sessionStorage web.Storage // nil falls back to memory
	if s, err := bun.NewSessionStorage(context.Background(), bun.DB); err != nil {
		slog.Error("sessions will not survive a restart", "err", err)
	} else {
		sessionStorage = s
	}

	store := web.NewSessionStore(web.SessionConfig{
		Storage:        sessionStorage,
		Expiration:     24 * time.Hour,
		CookieSecure:   envBool("COOKIE_SECURE", production),
		CookieHTTPOnly: true,
		CookieSameSite: "Lax",
	})

	// Each admin request re-checks the account still exists and its password is
	// unchanged, so a password change or deletion ends old sessions.
	adminRepo := bun.NewAdminRepository(bun.DB)
	authMiddleware := middleware.ProtectedVerified(store, func(ctx context.Context, username string) (string, error) {
		a, err := adminRepo.GetByUsername(ctx, username)
		if err != nil {
			return "", err
		}
		return a.PasswordHash, nil
	})
	accountMiddleware := middleware.AccountProtected(store)
	c := NewContainer(store, cfg)

	engine := SetupTemplateEngine()
	app := web.New(web.Config{
		Views:             engine,
		PassLocalsToViews: true,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		// Custom error handler — returns JSON for API calls, HTML for browser requests
		ErrorHandler: func(ctx *web.Ctx, err error) error {
			code := web.StatusInternalServerError
			msg := "Internal Server Error"
			if e, ok := err.(*web.Error); ok {
				code = e.Code
				msg = e.Message
			}
			// Unexpected errors can carry SQL and internal details: log them, but
			// show nobody (admin included) anything beyond the generic message.
			slog.Error("HTTP error", "status", code, "path", ctx.Path(), "actual_error", err.Error(), "ip", ctx.IP())
			if code >= web.StatusInternalServerError {
				msg = "Internal Server Error"
			}

			lang := ctx.Cookies("lang")
			if lang != "es" && lang != "en" {
				lang = "es"
			}

			if code == web.StatusNotFound {
				if ctx.Get("HX-Request") != "" {
					return ctx.Status(code).SendString(msg)
				}
				if renderErr := ctx.Status(code).Render("errors/404", web.Map{"Message": msg, "T": i18n.PrecomputedMaps[lang], "Lang": lang}); renderErr != nil {
					return ctx.Status(code).SendString(msg)
				}
				return nil
			}
			if ctx.Get("HX-Request") != "" {
				return ctx.Status(code).SendString(msg)
			}
			if renderErr := ctx.Status(code).Render("errors/500", web.Map{"Message": msg, "T": i18n.PrecomputedMaps[lang], "Lang": lang}); renderErr != nil {
				return ctx.Status(code).SendString(msg)
			}
			return nil
		},
	})

	// Outside Recover, so a recovered panic is logged as the 500 it becomes.
	app.Use(middleware.AccessLog())

	// A panic fails its own request (logged with its stack) instead of the server.
	app.Use(web.Recover())

	// Enable Security Headers.
	// CrossOriginEmbedderPolicy is left at "unsafe-none": helmet's default of
	// "require-corp" blocks cross-origin assets that don't send a
	// Cross-Origin-Resource-Policy header.
	app.Use(web.Helmet("unsafe-none"))

	// Enable CORS
	allowedOrigins, err := corsOrigins(production)
	if err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
	if strings.Contains(allowedOrigins, "*") {
		slog.Error("CORS_ORIGIN must list explicit origins: a wildcard is not allowed because credentials are enabled")
		os.Exit(1)
	}
	app.Use(web.CORS(web.CORSConfig{
		AllowOrigins:     strings.Split(allowedOrigins, ","),
		AllowHeaders:     "Origin, Content-Type, Accept",
		AllowCredentials: true,
	}))

	// Reject state-changing requests sent by other sites (CSRF).
	app.Use(middleware.SameOrigin(strings.Split(allowedOrigins, ",")...))

	// Enable gzip compression for all text-based responses (HTML, CSS, JS, JSON)
	app.Use(web.Compress())

	// Let the service worker control the whole site, not just /static/.
	app.Use(func(ctx *web.Ctx) error {
		if ctx.Path() == "/static/sw.js" {
			ctx.Set("Service-Worker-Allowed", "/")
		}
		return ctx.Next()
	})

	// Static files with caching headers
	app.Static("/static", "./static", web.Static{
		MaxAge: 86400, // 24 hours
	})
	app.Static("/open_tdm.jpeg", "./open_tdm.jpeg", web.Static{
		MaxAge: 86400,
	})
	app.Static("/favicon.ico", "./favicon.ico", web.Static{
		MaxAge: 86400,
	})

	// Global Translation Middleware
	app.Use(func(ctx *web.Ctx) error {
		lang := ctx.Cookies("lang")
		if lang != "es" && lang != "en" {
			lang = "es"
		}
		ctx.Locals("T", i18n.PrecomputedMaps[lang])
		ctx.Locals("Lang", lang)
		return ctx.Next()
	})

	// Non-blocking admin-session check, distinct from middleware.Protected:
	// this never redirects/blocks, it just exposes whether the visitor has a
	// valid admin session so templates (public and admin alike) can decide
	// where "home" points. PassLocalsToViews makes IsAdminSession available
	// in every template render without touching individual handlers.
	app.Use(func(ctx *web.Ctx) error {
		isAdmin := false
		isAccount := false
		if sess, err := store.Get(ctx); err == nil {
			isAdmin, _ = sess.Get("authenticated").(bool)
			isAccount, _ = sess.Get("account_authenticated").(bool)
		}
		ctx.Locals("IsAdminSession", isAdmin)
		ctx.Locals("IsAccountSession", isAccount)
		return ctx.Next()
	})

	SetupRoutes(app, c, authMiddleware, accountMiddleware)

	go func() {
		addr := ":" + cfg.Port
		slog.Info("Starting server", "addr", addr)
		if err := app.Listen(addr); err != nil {
			slog.Error("Server error", "err", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	slog.Info("Shutting down server...")
	// Render sends SIGKILL 30s after SIGTERM, so finish in-flight requests within that.
	if err := app.ShutdownWithTimeout(25 * time.Second); err != nil {
		slog.Error("Server forced to shutdown", "err", err)
	}
	// Let in-flight async domain-event handlers finish before the DB closes.
	drainCtx, cancelDrain := context.WithTimeout(context.Background(), 3*time.Second)
	if err := c.Dispatcher.Wait(drainCtx); err != nil {
		slog.Warn("Async handlers still running at shutdown", "err", err)
	}
	cancelDrain()
	if err := bun.DB.Close(); err != nil {
		slog.Error("Closing the database", "err", err)
	}
	slog.Info("Server exited")
}
