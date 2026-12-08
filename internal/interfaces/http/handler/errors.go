package handler

import (
	"database/sql"
	"errors"
	"html"
	"log/slog"
	"strings"

	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/tournament"

	"github.com/gofiber/fiber/v2"
)

// ErrorHandler maps domain and infrastructure errors to standard HTTP responses.
func ErrorHandler(err error) error {
	if err == nil {
		return nil
	}

	// If it's already a fiber error, pass it through
	if e, ok := err.(*fiber.Error); ok {
		return e
	}

	// Handle specific domain errors
	if errors.Is(err, event.ErrInvalidDates) ||
		errors.Is(err, tournament.ErrInvalidDivisionIDs) ||
		errors.Is(err, tournament.ErrInvalidTournamentName) ||
		errors.Is(err, tournament.ErrInvalidTournamentDates) {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}

	errMsg := err.Error()

	// Handle string matching for common validation/domain errors
	if errors.Is(err, errs.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		return fiber.NewError(fiber.StatusNotFound, "Resource not found")
	}

	if errors.Is(err, errs.ErrInvalid) {
		return fiber.NewError(fiber.StatusBadRequest, errMsg)
	}

	// Bun duplicate key constraint violation
	if strings.Contains(errMsg, "duplicate key") || strings.Contains(errMsg, "UNIQUE constraint") {
		return fiber.NewError(fiber.StatusConflict, "A resource with this identifier already exists")
	}

	// For everything else, return a generic 500 error.
	// You might want to log the original error here using a logger instance.
	return fiber.NewError(fiber.StatusInternalServerError, "Internal Server Error")
}

// inlineError is the score form's error line. Visitors only get messages
// ErrorHandler considers safe; unexpected errors can carry internal details.
func inlineError(c *fiber.Ctx, prefix string, err error) error {
	slog.Warn("score form error", "path", c.Path(), "err", err)
	msg := err.Error()
	if isAdmin, _ := c.Locals("IsAdminSession").(bool); !isAdmin {
		if e, ok := ErrorHandler(err).(*fiber.Error); ok {
			msg = e.Message
		}
	}
	return c.SendString("<div class='text-red-400 font-mono text-sm'>" + html.EscapeString(prefix+msg) + "</div>")
}
