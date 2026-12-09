package handler

import (
	"errors"
	"strconv"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"

	"table-tennis-backend/internal/application/division"
	divisionDomain "table-tennis-backend/internal/domain/division"
)

// WithHoldSettings wires the relegation protection form of the divisions page.
func (h *DivisionHandler) WithHoldSettings(uc *division.HoldSettingsUseCase) *DivisionHandler {
	h.holdSettings = uc
	return h
}

func (h *DivisionHandler) ShowProtection(c *web.Ctx) error {
	s, err := h.holdSettings.Get(c.Context())
	if err != nil {
		return c.Status(500).SendString(err.Error())
	}
	return renderProtection(c, s, false)
}

func (h *DivisionHandler) SaveProtection(c *web.Ctx) error {
	tournaments, errT := formInt16(c, "protection_tournaments")
	buffer, errB := formInt16(c, "relegation_buffer")
	if err := errors.Join(errT, errB); err != nil {
		return c.Status(400).SendString(divisionDomain.ErrInvalidHoldSettings.Error())
	}
	s := divisionDomain.HoldSettings{ProtectionTournaments: tournaments, RelegationBuffer: buffer}
	if err := h.holdSettings.Save(c.Context(), s); err != nil {
		if errors.Is(err, divisionDomain.ErrInvalidHoldSettings) {
			return c.Status(400).SendString(err.Error())
		}
		return c.Status(500).SendString(err.Error())
	}
	return renderProtection(c, s, true)
}

func renderProtection(c *web.Ctx, s divisionDomain.HoldSettings, saved bool) error {
	return c.Render("admin/partials/division-protection", merge(tMap(getLang(c)), web.Map{"Settings": s, "Saved": saved}))
}

func formInt16(c *web.Ctx, name string) (int16, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(c.FormValue(name)), 10, 16)
	return int16(v), err
}
