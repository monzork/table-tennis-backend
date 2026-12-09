package handler

import (
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"

	"table-tennis-backend/internal/domain/errs"
)

func TestInlineError(t *testing.T) {
	app := web.New()
	app.Get("/", func(c *web.Ctx) error {
		c.Locals("IsAdminSession", c.Query("admin") == "1")
		err := errors.New(c.Query("msg"))
		if c.Query("invalid") == "1" {
			err = errs.Invalid("%s", err)
		}
		return inlineError(c, "", err)
	})
	for query, want := range map[string]string{
		"invalid=1&msg=invalid+set+score:+<script>": "invalid set score: &lt;script&gt;",
		"msg=SQL+logic+error":                       "Internal Server Error",
		"msg=SQL+logic+error&admin=1":               "SQL logic error",
	} {
		resp, err := app.Test(httptest.NewRequest("GET", "/?"+query, nil))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		if !strings.Contains(string(body), want) {
			t.Errorf("%s: got %s, want %q", query, body, want)
		}
	}
}
