package handler

import (
	"strconv"

	"table-tennis-backend/internal/interfaces/http/i18n"

	"github.com/gofiber/fiber/v2"
)

// msg is the server message for key in the requester's language.
func msg(c *fiber.Ctx, key string) string {
	return i18n.T(getLang(c), key)
}

// toastTrigger is an HX-Trigger value that shows a toast. Browsers read headers
// as Latin-1, so accented text is sent as \u escapes.
func toastTrigger(text, kind string) string {
	return `{"show-toast": {"message": ` + strconv.QuoteToASCII(text) + `, "type": "` + kind + `"}}`
}
