package handler

import (
	"fmt"
	"strconv"
	"table-tennis-backend/internal/interfaces/http/web"

	"table-tennis-backend/internal/interfaces/http/i18n"
)

// msg is the server message for key in the requester's language.
func msg(c *web.Ctx, key string) string {
	return i18n.T(getLang(c), key)
}

// toastTrigger is an HX-Trigger value that shows a toast and fires any other
// events named. Browsers read headers as Latin-1, so accented text is sent as
// \u escapes.
func toastTrigger(text, kind string, events ...string) string {
	out := `{"show-toast": {"message": ` + strconv.QuoteToASCII(text) + `, "type": "` + kind + `"}`
	for _, e := range events {
		out += `, "` + e + `": true`
	}
	return out + `}`
}

// resultText is "A defeated B" in the requester's language, or fallback when
// the match has no winner.
func resultText(c *web.Ctx, winner, a, b, fallback string) string {
	switch winner {
	case "A":
		return fmt.Sprintf(msg(c, "msg.defeated"), a, b)
	case "B":
		return fmt.Sprintf(msg(c, "msg.defeated"), b, a)
	}
	return fallback
}
