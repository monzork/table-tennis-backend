package main

import (
	"context"
	"os"
	"strings"
	"table-tennis-backend/internal/infrastructure/persistence/bun"
	"table-tennis-backend/internal/interfaces/http/handler"
	"table-tennis-backend/internal/interfaces/http/middleware"
	"table-tennis-backend/internal/interfaces/http/web"
	"time"
)

func SetupRoutes(app *web.App, c *Container, authMiddleware web.Handler, accountMiddleware web.Handler) {
	// ==========================================
	// HEALTH CHECK
	// ==========================================

	// Liveness only (Render restarts the app when this fails): it must not depend
	// on the database, or a database blip would restart a healthy server.
	app.Get("/health", func(ctx *web.Ctx) error {
		return ctx.JSON(web.Map{"status": "ok"})
	})

	// Readiness: the database answers. For uptime monitors, not for Render's
	// health check, because every call wakes a serverless Postgres.
	app.Get("/health/ready", web.Limiter(web.LimiterConfig{Max: 30, Expiration: time.Minute}), func(ctx *web.Ctx) error {
		pingCtx, cancel := context.WithTimeout(ctx.Context(), 2*time.Second)
		defer cancel()
		if err := bun.DB.PingContext(pingCtx); err != nil {
			return ctx.Status(web.StatusServiceUnavailable).JSON(web.Map{"status": "database unavailable"})
		}
		return ctx.JSON(web.Map{"status": "ok"})
	})

	// Called on a schedule (e.g. daily by a Raspberry Pi) so the free Supabase project isn't paused;
	// the keep-alive decides when a ping is actually due.
	app.Get("/health/storage", web.Limiter(web.LimiterConfig{Max: 6, Expiration: time.Minute}), middleware.SharedSecret(os.Getenv("HEALTH_TOKEN")), func(ctx *web.Ctx) error {
		if c.StorageKeepAlive == nil {
			return ctx.Status(web.StatusNotFound).JSON(web.Map{"status": "storage not configured"})
		}
		pinged, err := c.StorageKeepAlive.Run(ctx.Context())
		if err != nil {
			return ctx.Status(web.StatusServiceUnavailable).JSON(web.Map{"status": "error"})
		}
		return ctx.JSON(web.Map{"status": "ok", "pinged": pinged})
	})

	// ==========================================
	// PUBLIC ROUTES
	// ==========================================

	// Rankings
	app.Get("/rankings/singles", c.LeaderboardHandler.GetSingles)
	app.Get("/rankings/doubles", c.LeaderboardHandler.GetDoubles)

	// Redirect Root to Public Rankings
	app.Get("/", func(ctx *web.Ctx) error {
		return ctx.Redirect("/rankings/singles")
	})

	// Public Tournaments List
	app.Get("/tournaments", c.TournamentHandler.PublicList)

	// Public Detail Views
	app.Get("/events/:id", c.EventHandler.PublicRedirectToTournament)
	app.Get("/events/:id/tv", c.EventHandler.PublicTVDashboard)
	app.Get("/categories/:id", c.EventHandler.PublicDetail)
	app.Get("/tournaments/:id", c.TournamentHandler.PublicDetail)
	app.Get("/tournaments/:id/tv", c.TournamentHandler.PublicTVDashboard)

	app.Get("/players/department-input", c.PublicHandler.DepartmentInput)
	app.Get("/players/:id/stats", c.PlayerHandler.PublicStats)

	// Public Dashboard
	app.Get("/dashboard", c.DashboardHandler.Public)

	// Language Switcher
	app.Get("/lang/:locale", c.PublicHandler.SetLang)

	// Sitemap
	app.Get("/sitemap.xml", c.PublicHandler.Sitemap)

	// Public Score Entry & Match Starting Endpoints
	app.Get("/public/matches/score/form", c.MatchHandler.ShowPublicScoreForm)
	app.Post("/public/matches/score/form", c.MatchHandler.ShowPublicScoreForm)
	// These stay public on purpose: the QR-code flow lets anyone at the table
	// score without logging in. The optional PIN only attributes the update to a
	// participant; it is not an access check. Abuse is bounded by a per-client,
	// per-match rate limit instead.
	scoreLimit := middleware.RateLimitBy(120, func(ctx *web.Ctx) string {
		return ctx.Path() + "|" + ctx.FormValue("matchId")
	})
	app.Post("/public/matches/score/update", scoreLimit, c.MatchHandler.UpdatePublicScore)
	// Players start matches from their own phones; the limit only stops abuse.
	startLimit := middleware.RateLimit(30)
	app.Post("/public/matches/start", startLimit, c.MatchHandler.Start)
	app.Post("/public/matches/:id/start", startLimit, c.MatchHandler.Start)

	// QR-code score entry — shareable per-match URL
	app.Get("/score/:matchId", c.MatchHandler.ShowMatchScorePage)
	app.Get("/score/t/:tournamentId/table/:tableNumber", c.MatchHandler.ShowTableScorePage)
	app.Get("/score/e/:eventId/table/:tableNumber", c.MatchHandler.ShowTableScorePage)

	// Umpire's point-by-point scoreboard
	app.Get("/score/:matchId/live", c.MatchHandler.ShowLiveScorePage)
	app.Get("/score/t/:tournamentId/table/:tableNumber/live", c.MatchHandler.ShowTableLiveScorePage)
	app.Get("/score/e/:eventId/table/:tableNumber/live", c.MatchHandler.ShowTableLiveScorePage)
	// Public by design (QR flow); a point per second per client per match/table
	// is far more than real scoring needs.
	liveLimit := middleware.RateLimitBy(240, func(ctx *web.Ctx) string { return ctx.Path() })
	app.Post("/score/:matchId/live", liveLimit, c.MatchHandler.UpdateLiveScore)
	app.Post("/score/t/:tournamentId/table/:tableNumber/live", liveLimit, c.MatchHandler.UpdateTableLiveScore)
	app.Post("/score/e/:eventId/table/:tableNumber/live", liveLimit, c.MatchHandler.UpdateTableLiveScore)

	// QR Code generation endpoint
	app.Get("/qr", middleware.RateLimit(60), c.QRHandler.Generate)

	// Admin Score Form: public on purpose, the QR-code flow opens it without a login.
	app.Get("/admin/matches/score/form", c.MatchHandler.ShowScoreForm)
	app.Post("/admin/matches/score/form", c.MatchHandler.ShowScoreForm)

	app.Get("/players/import/template", c.PlayerHandler.ImportTemplate) // public template download

	// Push Notifications
	app.Get("/api/vapid-public-key", func(ctx *web.Ctx) error {
		return ctx.SendString(c.NotificationHandler.GetVAPIDPublicKey())
	})
	app.Post("/api/notifications/subscribe", middleware.RateLimit(10), c.NotificationHandler.Subscribe)

	// ==========================================
	// WEBSOCKET ROUTES
	// ==========================================

	app.Use("/ws", func(ctx *web.Ctx) error {
		if ctx.IsWebSocketUpgrade() {
			// Only allow same-origin or explicitly permitted origins
			origin := ctx.Get("Origin")
			host := string(ctx.Request().Host())
			if origin != "" && origin != "http://"+host && origin != "https://"+host {
				return ctx.Status(web.StatusForbidden).SendString("Cross-origin WebSocket connections not allowed")
			}
			ctx.Locals("allowed", true)
			return ctx.Next()
		}
		return web.ErrUpgradeRequired
	})
	app.Get("/ws/brackets/:tournamentId", web.WebSocket(handler.WsBracketHandler))

	// ==========================================
	// AUTHENTICATION ROUTES
	// ==========================================

	loginLimiter := web.Limiter(web.LimiterConfig{
		Max:        10,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(ctx *web.Ctx) string {
			return ctx.IP()
		},
		LimitReached: func(ctx *web.Ctx) error {
			return ctx.Status(web.StatusTooManyRequests).SendString("Too many login attempts. Please wait a minute.")
		},
	})
	// Also throttle per username and address, so one client cannot hammer an
	// account, yet an attacker cannot lock the real admin out from elsewhere.
	userLimiter := web.Limiter(web.LimiterConfig{
		Max:        20,
		Expiration: 5 * time.Minute,
		KeyGenerator: func(ctx *web.Ctx) string {
			return loginUserKey(ctx.FormValue("username"), ctx.IP())
		},
		LimitReached: func(ctx *web.Ctx) error {
			return ctx.Status(web.StatusTooManyRequests).SendString("Too many login attempts. Please wait a few minutes.")
		},
	})

	app.Get("/admin/login", c.AuthHandler.ShowLogin)
	app.Post("/admin/login", loginLimiter, userLimiter, c.AuthHandler.Login)
	app.Post("/admin/logout", c.AuthHandler.Logout)

	// ==========================================
	// GUARDIAN ACCOUNT AREA (entirely separate from /admin)
	// ==========================================

	app.Get("/account/login", c.AccountHandler.ShowLogin)
	app.Get("/account/google/login", loginLimiter, c.AccountHandler.GoogleLogin)
	app.Get("/account/google/callback", c.AccountHandler.GoogleCallback)
	app.Post("/account/logout", c.AccountHandler.Logout)

	accountGroup := app.Group("/account")
	accountGroup.Use(accountMiddleware)
	accountGroup.Get("/", c.AccountHandler.Dashboard)
	accountGroup.Get("/me", c.AccountHandler.ShowMyInfo)
	accountGroup.Put("/me", c.AccountHandler.UpdateMyInfo)
	accountGroup.Get("/players/new", c.AccountHandler.ShowAddChildForm)
	accountGroup.Post("/players", c.AccountHandler.CreateChild)
	accountGroup.Get("/players/claim", c.AccountHandler.ShowClaimForm)
	accountGroup.Get("/players/claim/search", c.AccountHandler.SearchClaimable)
	accountGroup.Post("/players/:id/claim", c.AccountHandler.ClaimPlayer)
	accountGroup.Get("/players/:id", c.AccountHandler.PlayerDetail)
	accountGroup.Get("/players/:id/edit", c.AccountHandler.EditPlayer)
	accountGroup.Put("/players/:id", c.AccountHandler.UpdatePlayer)
	accountGroup.Get("/pending-matches", c.AccountHandler.PendingMatches)
	accountGroup.Post("/matches/:matchId/propose-score", c.AccountHandler.ProposeScore)
	accountGroup.Post("/matches/:matchId/confirm-score", c.AccountHandler.ConfirmScore)
	accountGroup.Post("/matches/:matchId/reject-score", c.AccountHandler.RejectScore)

	// ==========================================
	// PROTECTED ADMIN DASHBOARD / VIEW GROUPS
	// ==========================================

	admin := app.Group("/admin")
	admin.Use(authMiddleware)

	admin.Get("/", c.AdminHandler.Dashboard)
	admin.Get("/players", c.AdminHandler.Players)
	admin.Get("/players/export", c.PlayerHandler.ExportExcel)

	admin.Get("/players/options", c.AdminHandler.PlayerOptions)
	admin.Get("/tournaments", c.AdminHandler.Tournaments)
	admin.Get("/tournaments/new", c.AdminHandler.TournamentForm) // before /tournaments/:id
	admin.Get("/divisions", c.AdminHandler.Divisions)
	admin.Get("/player-field", c.AdminHandler.NewPlayerField)

	// ==========================================
	// PROTECTED API / FORM ENDPOINTS
	// ==========================================

	api := app.Group("/")
	api.Use(authMiddleware)

	// Players API
	api.Post("/players", c.PlayerHandler.Register)
	api.Get("/players/search", c.PlayerHandler.Search)
	api.Post("/players/search/cards", c.PlayerHandler.SearchSelectionCards)
	api.Get("/players/:id/edit", c.PlayerHandler.ShowEditForm)
	api.Get("/players/:id/id-photo/:side", c.PlayerHandler.IDPhoto)
	api.Put("/players/:id", c.PlayerHandler.Update)
	api.Post("/players/:id/link-account", c.PlayerHandler.LinkAccount)
	api.Post("/players/:id/unlink-account", c.PlayerHandler.UnlinkAccount)
	api.Post("/players/:id/deactivate", c.PlayerHandler.Deactivate)
	api.Post("/players/:id/activate", c.PlayerHandler.Activate)
	api.Post("/players/:id/approve-claim", c.AdminHandler.ApproveClaim)
	api.Post("/players/:id/reject-claim", c.AdminHandler.RejectClaim)
	api.Delete("/players/:id", c.PlayerHandler.Delete)
	api.Post("/players/import", c.PlayerHandler.Import)

	// Events API
	admin.Get("/events/:id", c.EventHandler.Detail)
	admin.Get("/events/:id/board", c.EventHandler.Board)
	admin.Get("/events/:id/board/columns", c.EventHandler.BoardColumns)
	api.Post("/events", c.EventHandler.Create)
	api.Get("/events/:id/edit", c.EventHandler.ShowEditForm)
	api.Put("/events/:id", c.EventHandler.Update)
	api.Delete("/events/:id", c.EventHandler.Delete)
	admin.Post("/events/:id/finish", c.EventHandler.Finish)
	admin.Get("/events/:id/export", c.EventHandler.Export)
	admin.Get("/events/:id/export/pdf", c.EventHandler.ExportPDF)
	admin.Post("/events/:id/teams", c.EventHandler.CreateTeam)
	admin.Delete("/events/:id/teams/:teamId", c.EventHandler.DeleteTeam)
	admin.Post("/events/:id/teams/:teamId/players", c.EventHandler.AssignPlayerToTeam)
	admin.Delete("/events/:id/teams/:teamId/players/:playerId", c.EventHandler.RemovePlayerFromTeam)
	admin.Post("/events/:id/groups", c.EventHandler.AddGroup)
	admin.Post("/events/:id/officials", c.EventHandler.AddOfficial)
	admin.Delete("/events/:id/officials/:playerId", c.EventHandler.RemoveOfficial)
	admin.Post("/events/:id/move-player", c.EventHandler.MovePlayer)
	admin.Post("/events/:id/players/:playerId/unassign", c.EventHandler.UnassignPlayer)
	admin.Post("/events/:id/players/:playerId/forfeit", c.EventHandler.ForfeitParticipant)
	admin.Post("/events/:id/save-knockout-seeds", c.EventHandler.SaveKnockoutSeeds)
	admin.Post("/events/:id/toggle-seeding-lock", c.EventHandler.ToggleSeedingLock)
	admin.Post("/events/:id/divisions/:divId/start-knockout", c.EventHandler.StartKnockout)
	admin.Post("/events/:id/regenerate-seeds", c.EventHandler.RegenerateGroupSeeds)
	admin.Post("/events/:id/participants/elo-before", c.EventHandler.UpdateParticipantEloBefore)
	admin.Post("/events/:id/recalculate-elo", c.EventHandler.RecalculateElo)
	api.Delete("/events/:id/participants/:playerId", c.EventHandler.RemoveParticipant)

	// Tournaments API
	admin.Get("/tournaments/division-select", c.AdminHandler.DivisionSelect)
	admin.Get("/tournaments/:id", c.TournamentHandler.Detail)
	admin.Get("/tournaments/:id/board", c.TournamentHandler.AdminBoard)
	admin.Get("/tournaments/:id/board/columns", c.TournamentHandler.BoardColumns)
	admin.Get("/tournaments/:id/edit", c.TournamentHandler.ShowEditForm)
	api.Post("/tournaments", c.TournamentHandler.Create)
	admin.Post("/tournaments/:id/auto-enroll", c.TournamentHandler.AutoEnroll)
	api.Put("/tournaments/:id", c.TournamentHandler.Update)
	api.Delete("/tournaments/:id", c.TournamentHandler.Delete)
	api.Post("/tournaments/bulk-delete", c.TournamentHandler.DeleteBulk)

	// Matches API
	admin.Post("/matches/score/update", c.MatchHandler.UpdateScore)
	api.Post("/matches/create", c.MatchHandler.Create)
	api.Post("/matches/finish", c.MatchHandler.Finish)
	api.Post("/matches/:id/start", c.MatchHandler.Start)
	api.Post("/matches/:id/table", c.MatchHandler.MoveTable)
	api.Post("/matches/:id/reset", c.MatchHandler.Reset)
	api.Get("/matches/:id/score-form", c.MatchHandler.ShowScoreForm)
	api.Put("/matches/:id/score", c.MatchHandler.UpdateScore)
	api.Post("/matches/:id/confirm-proposal", c.MatchHandler.AdminConfirmProposal)

	// Divisions API
	api.Get("/divisions", c.DivisionHandler.ShowEditForm)
	api.Get("/divisions/protection", c.DivisionHandler.ShowProtection)
	api.Post("/divisions/protection", c.DivisionHandler.SaveProtection)
	api.Get("/divisions/:id/edit", c.DivisionHandler.ShowEditForm)
	api.Post("/divisions", c.DivisionHandler.CreateOrUpdate)
	api.Delete("/divisions/:id", c.DivisionHandler.Delete)

	// Reports API
	admin.Get("/tournaments/:id/export/pdf", c.TournamentHandler.ExportEventPDF)
	admin.Post("/notifications/broadcast", c.NotificationHandler.Broadcast)
	admin.Post("/notifications/test", c.NotificationHandler.TestBroadcast)
	admin.Get("/qr", c.MatchHandler.QRModal)
	admin.Get("/qr/print", c.MatchHandler.QRPrint)
}

// loginUserKey keys the per-username limiter on username and client address.
func loginUserKey(username, ip string) string {
	return "user|" + strings.ToLower(strings.TrimSpace(username)) + "|" + ip
}
