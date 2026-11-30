package handler

import (
	"strconv"
	"strings"

	"table-tennis-backend/internal/domain/division"

	"github.com/gofiber/fiber/v2"
)

// WithHoldSettings wires the relegation protection form of the divisions page.
func (h *DivisionHandler) WithHoldSettings(repo division.HoldSettingsRepository) *DivisionHandler {
	h.holdSettings = repo
	return h
}

func (h *DivisionHandler) ShowProtection(c *fiber.Ctx) error {
	s, err := h.holdSettings.GetHoldSettings(c.Context())
	if err != nil {
		return c.Status(500).SendString(err.Error())
	}
	return renderProtection(c, s, false)
}

func (h *DivisionHandler) SaveProtection(c *fiber.Ctx) error {
	tournaments, okT := formCount(c, "protection_tournaments", 100)
	buffer, okB := formCount(c, "relegation_buffer", 1000)
	if !okT || !okB {
		return c.Status(400).SendString("protection values must be whole numbers within range")
	}
	s := division.HoldSettings{ProtectionTournaments: tournaments, RelegationBuffer: buffer}
	if err := h.holdSettings.SaveHoldSettings(c.Context(), s); err != nil {
		return c.Status(500).SendString(err.Error())
	}
	return renderProtection(c, s, true)
}

func renderProtection(c *fiber.Ctx, s division.HoldSettings, saved bool) error {
	return c.Render("admin/partials/division-protection", merge(tMap(getLang(c)), fiber.Map{"Settings": s, "Saved": saved}))
}

// formCount reads a whole number between 0 and limit.
func formCount(c *fiber.Ctx, name string, limit int16) (int16, bool) {
	v, err := strconv.ParseInt(strings.TrimSpace(c.FormValue(name)), 10, 16)
	if err != nil || v < 0 || v > int64(limit) {
		return 0, false
	}
	return int16(v), true
}
