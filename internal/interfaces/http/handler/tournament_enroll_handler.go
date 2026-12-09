package handler

import (
	"errors"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"table-tennis-backend/internal/domain/bracket"
	"table-tennis-backend/internal/interfaces/http/web"

	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/interfaces/http/i18n"
)

func (h *TournamentHandler) WithAutoEnroll(uc *event.AutoEnrollUseCase) *TournamentHandler {
	h.autoEnrollUC = uc
	return h
}

// AutoEnroll adds the picked players to the youth events matching their sex and
// age, one result line each. The page refreshes itself on "youth-enrolled".
// Route: POST /admin/tournaments/:id/auto-enroll
func (h *TournamentHandler) AutoEnroll(c *web.Ctx) error {
	if h.autoEnrollUC == nil {
		return c.SendStatus(web.StatusNotFound)
	}
	lang := getLang(c)
	ids := formValues(c, "playerId")
	// Always 200: htmx doesn't swap in the body of an error response.
	if len(ids) == 0 {
		return c.Type("html").SendString(html.EscapeString(i18n.T(lang, "admin.auto_enroll.none")))
	}
	var results []event.AutoEnrollResult
	var err error
	if eventID := c.FormValue("eventId"); eventID != "" {
		results, err = h.autoEnrollUC.ExecuteInto(c.Context(), c.Params("id"), eventID, ids)
	} else {
		results, err = h.autoEnrollUC.Execute(c.Context(), c.Params("id"), ids)
	}
	if err != nil {
		slog.Error("auto enroll failed", "tournamentID", c.Params("id"), "err", err)
		return c.Type("html").SendString(html.EscapeString(i18n.T(lang, "admin.auto_enroll.failed")))
	}
	// Sign-ups go in a toast; whatever needs attention stays on the page.
	var added, problems []string
	for _, r := range results {
		var key string
		switch {
		case r.Err == nil:
			key = "admin.auto_enroll.done"
		case errors.Is(r.Err, event.ErrWomenOnly):
			key = "admin.auto_enroll.women_only"
		case errors.Is(r.Err, event.ErrAgeNotEligible):
			key = "admin.auto_enroll.too_old"
		case errors.Is(r.Err, event.ErrSuspectBirthdate):
			key = "admin.auto_enroll.bad_birthdate"
		case errors.Is(r.Err, event.ErrNoMatchingEvent):
			key = "admin.auto_enroll.no_event"
		case errors.Is(r.Err, event.ErrAlreadyEnrolled):
			key = "admin.auto_enroll.already"
		default:
			slog.Error("auto enroll failed", "tournamentID", c.Params("id"), "err", r.Err)
			key = "admin.auto_enroll.failed"
		}
		msg := i18n.T(lang, key)
		if r.Player != nil {
			msg = r.Player.FirstName + " " + r.Player.LastName + ": " + msg
		}
		if r.Err == nil || errors.Is(r.Err, event.ErrAlreadyEnrolled) {
			msg += " " + bracket.DisplayName(lang, r.Event.Name)
		}
		if r.NotDrawn {
			msg += " " + i18n.T(lang, "admin.auto_enroll.not_drawn")
		}
		if r.Err == nil {
			added = append(added, msg)
		}
		if r.Err != nil || r.NotDrawn {
			problems = append(problems, html.EscapeString(msg))
		}
	}
	if len(added) > 0 {
		text := strings.Join(added, "\n")
		if len(added) > 5 { // a longer list would run off the screen
			text = fmt.Sprintf("%d %s", len(added), i18n.T(lang, "admin.auto_enroll.count"))
		}
		c.Set("HX-Trigger", toastTrigger(text, "success", "youth-enrolled"))
	}
	return c.Type("html").SendString(strings.Join(problems, "<br>"))
}
