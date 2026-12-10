package handler

import (
	"database/sql"
	"errors"
	"html"
	"log/slog"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"

	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/tournament"
)

// ErrorHandler maps domain and infrastructure errors to standard HTTP responses.
func ErrorHandler(err error) error {
	if err == nil {
		return nil
	}

	// If it's already a fiber error, pass it through
	if e, ok := err.(*web.Error); ok {
		return e
	}

	// Handle specific domain errors
	if errors.Is(err, event.ErrInvalidDates) ||
		errors.Is(err, tournament.ErrInvalidDivisionIDs) ||
		errors.Is(err, tournament.ErrInvalidTournamentName) ||
		errors.Is(err, tournament.ErrInvalidTournamentDates) {
		return web.NewError(web.StatusBadRequest, err.Error())
	}

	errMsg := err.Error()

	// Handle string matching for common validation/domain errors
	if errors.Is(err, errs.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		return web.NewError(web.StatusNotFound, "Resource not found")
	}

	if errors.Is(err, errs.ErrInvalid) {
		return web.NewError(web.StatusBadRequest, errMsg)
	}

	// Bun duplicate key constraint violation
	if strings.Contains(errMsg, "duplicate key") || strings.Contains(errMsg, "UNIQUE constraint") {
		return web.NewError(web.StatusConflict, "A resource with this identifier already exists")
	}

	// For everything else, return a generic 500 error.
	// You might want to log the original error here using a logger instance.
	return web.NewError(web.StatusInternalServerError, "Internal Server Error")
}

// inlineError is the score form's error line. Visitors only get messages
// ErrorHandler considers safe; unexpected errors can carry internal details.
func inlineError(c *web.Ctx, prefix string, err error) error {
	slog.Warn("score form error", "path", c.Path(), "err", err)
	msg := err.Error()
	if isAdmin, _ := c.Locals("IsAdminSession").(bool); !isAdmin {
		if e, ok := ErrorHandler(err).(*web.Error); ok {
			msg = e.Message
		}
	}
	return errorLine(c, html.EscapeString(prefix+msg))
}

// errorLine sends the score form's error line; text must already be safe HTML.
func errorLine(c *web.Ctx, text string) error {
	return c.SendString("<div class='text-red-400 font-mono text-sm'>" + text + "</div>")
}
