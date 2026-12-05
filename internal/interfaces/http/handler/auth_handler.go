package handler

import (
	"log/slog"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
	"table-tennis-backend/internal/domain/security"
	"table-tennis-backend/internal/infrastructure/persistence/bun"
	"table-tennis-backend/internal/interfaces/http/i18n"
)

type AuthHandler struct {
	store     *session.Store
	adminRepo *bun.AdminRepository
	hasher    security.PasswordHasher
}

func NewAuthHandler(store *session.Store, adminRepo *bun.AdminRepository, hasher security.PasswordHasher) *AuthHandler {
	return &AuthHandler{store: store, adminRepo: adminRepo, hasher: hasher}
}

// ShowLogin renders the login page
func (h *AuthHandler) ShowLogin(c *fiber.Ctx) error {
	// If already logged in, redirect to admin
	sess, err := h.store.Get(c)
	if err == nil {
		if auth := sess.Get("authenticated"); auth != nil && auth.(bool) {
			return c.Redirect("/admin")
		}
	}
	// Note: We use the public layout because we don't want the admin nav menu on login
	lang := getLang(c)
	return c.Render("admin/login", merge(tMap(lang), fiber.Map{
		"Title":     i18n.T(lang, "nav.singles"),
		"CSRFToken": c.Locals("CSRFToken"),
	}), "layouts/public")
}

// Login validates credentials and establishes session
func (h *AuthHandler) Login(c *fiber.Ctx) error {
	var body struct {
		Username string `json:"username" form:"username"`
		Password string `json:"password" form:"password"`
	}

	if err := c.BodyParser(&body); err != nil {
		lang := getLang(c)
		return c.Render("admin/login", merge(tMap(lang), fiber.Map{"Error": i18n.T(lang, "admin.login.err_invalid_form"), "CSRFToken": c.Locals("CSRFToken")}), "layouts/public")
	}

	admin, err := h.adminRepo.GetByUsername(c.Context(), body.Username)
	if err != nil || admin == nil {
		lang := getLang(c)
		return c.Render("admin/login", merge(tMap(lang), fiber.Map{"Error": i18n.T(lang, "admin.login.err_invalid_creds"), "CSRFToken": c.Locals("CSRFToken")}), "layouts/public")
	}

	if err := h.hasher.Compare(admin.PasswordHash, body.Password); err != nil {
		lang := getLang(c)
		return c.Render("admin/login", merge(tMap(lang), fiber.Map{"Error": i18n.T(lang, "admin.login.err_invalid_creds"), "CSRFToken": c.Locals("CSRFToken")}), "layouts/public")
	}

	sess, err := h.store.Get(c)
	if err != nil {
		lang := getLang(c)
		return c.Render("admin/login", merge(tMap(lang), fiber.Map{"Error": i18n.T(lang, "admin.login.err_session"), "CSRFToken": c.Locals("CSRFToken")}), "layouts/public")
	}

	// Upgrade hashes stored with a lower cost while the plain password is at hand.
	// Best effort: a failure here must not block a valid login.
	if h.hasher.NeedsRehash(admin.PasswordHash) {
		if hashed, err := h.hasher.Hash(body.Password); err == nil {
			admin.PasswordHash = hashed
			if err := h.adminRepo.Save(c.Context(), admin); err != nil {
				slog.Warn("Could not upgrade admin password hash", "err", err)
			}
		}
	}

	// New session ID on privilege change, so a planted cookie can't be reused (session fixation).
	if err := sess.Regenerate(); err != nil {
		lang := getLang(c)
		return c.Render("admin/login", merge(tMap(lang), fiber.Map{"Error": i18n.T(lang, "admin.login.err_session"), "CSRFToken": c.Locals("CSRFToken")}), "layouts/public")
	}
	sess.Set("authenticated", true)
	sess.Set("admin_username", admin.Username)
	if err := sess.Save(); err != nil {
		lang := getLang(c)
		return c.Render("admin/login", merge(tMap(lang), fiber.Map{"Error": i18n.T(lang, "admin.login.err_save_session"), "CSRFToken": c.Locals("CSRFToken")}), "layouts/public")
	}

	// Use HTMX redirect header if it's an HTMX request, otherwise normal redirect
	if c.Get("HX-Request") == "true" {
		c.Set("HX-Redirect", "/admin")
		return c.SendStatus(200)
	}
	return c.Redirect("/admin")
}

// Logout clears the session
func (h *AuthHandler) Logout(c *fiber.Ctx) error {
	sess, err := h.store.Get(c)
	if err == nil {
		sess.Destroy()
	}
	return c.Redirect("/admin/login")
}
