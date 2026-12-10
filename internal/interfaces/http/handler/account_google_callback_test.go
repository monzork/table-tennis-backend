package handler_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	accountApp "table-tennis-backend/internal/application/account"
	"table-tennis-backend/internal/domain/account"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
	"table-tennis-backend/internal/interfaces/http/handler"
	"table-tennis-backend/internal/interfaces/http/web"
)

// stubIdentity is a "sign in with" service that answers from memory.
type stubIdentity struct {
	info *account.Identity
	err  error
}

func (s stubIdentity) AuthCodeURL(state string) string { return "https://idp.test/auth?state=" + state }
func (s stubIdentity) Exchange(context.Context, string) (*account.Identity, error) {
	return s.info, s.err
}

// googleCallbackApp serves the Google login and callback routes over an
// in-memory database; failing the database makes the account step error.
func googleCallbackApp(t *testing.T, idp stubIdentity, breakDB bool) *web.App {
	t.Helper()
	db, err := SetupTestDB()
	if err != nil {
		t.Fatal(err)
	}
	if breakDB {
		db.Close()
	}
	views := fstest.MapFS{
		"account/login.html":  {Data: []byte(`login:{{.Error}}`)},
		"layouts/public.html": {Data: []byte(`{{embed}}`)},
	}
	app := web.New(web.Config{Views: web.NewTemplates(views, ".html"), PassLocalsToViews: true})
	store := web.NewSessionStore(web.SessionConfig{})
	h := handler.NewAccountHandler(store, idp,
		accountApp.NewLoginWithGoogleUseCase(bunRepo.NewAccountRepository(db)),
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	app.Get("/login", h.GoogleLogin)
	app.Get("/callback", h.GoogleCallback)
	return app
}

// startGoogleLogin begins the flow and returns the session cookie and state.
func startGoogleLogin(t *testing.T, app *web.App) (cookie, state string) {
	t.Helper()
	resp, err := app.Test(httptest.NewRequest("GET", "/login", nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range resp.Header.Values("Set-Cookie") {
		if strings.HasPrefix(v, "session_id=") {
			cookie = strings.Split(v, ";")[0]
		}
	}
	u, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || cookie == "" {
		t.Fatalf("login redirect %q cookie %q: %v", resp.Header.Get("Location"), cookie, err)
	}
	return cookie, u.Query().Get("state")
}

func callback(t *testing.T, app *web.App, cookie, query string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req := httptest.NewRequest("GET", "/callback?"+query, nil)
	req.Header.Set("Cookie", cookie)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	b := new(strings.Builder)
	buf := make([]byte, 512)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return resp, b.String()
}

func TestGoogleCallback_ErrorPathsRenderTheLoginPage(t *testing.T) {
	t.Run("Google rejects the code", func(t *testing.T) {
		app := googleCallbackApp(t, stubIdentity{err: errors.New("bad code")}, false)
		cookie, state := startGoogleLogin(t, app)
		resp, body := callback(t, app, cookie, "state="+state+"&code=x", map[string]string{"Cookie": cookie, "Accept-Language": "en"})
		if resp.StatusCode != 200 || !strings.HasPrefix(body, "login:") || body == "login:" {
			t.Errorf("want the login page with an error, got %d %q", resp.StatusCode, body)
		}
	})
	t.Run("the account cannot be saved", func(t *testing.T) {
		app := googleCallbackApp(t, stubIdentity{info: &account.Identity{Sub: "s", Email: "a@b.com", Name: "A"}}, true)
		cookie, state := startGoogleLogin(t, app)
		resp, body := callback(t, app, cookie, "state="+state+"&code=x", nil)
		if resp.StatusCode != 200 || body == "login:" || !strings.HasPrefix(body, "login:") {
			t.Errorf("want the login page with an error, got %d %q", resp.StatusCode, body)
		}
		if loc := resp.Header.Get("Location"); loc != "" {
			t.Errorf("must not sign in, redirected to %q", loc)
		}
	})
}

func TestGoogleCallback_SignsInAndRedirects(t *testing.T) {
	idp := stubIdentity{info: &account.Identity{Sub: "sub-1", Email: "a@b.com", Name: "Ana"}}

	t.Run("a browser is redirected to the account page", func(t *testing.T) {
		app := googleCallbackApp(t, idp, false)
		cookie, state := startGoogleLogin(t, app)
		resp, _ := callback(t, app, cookie, "state="+state+"&code=ok", nil)
		if resp.StatusCode != 302 || resp.Header.Get("Location") != "/account" {
			t.Errorf("got %d %q", resp.StatusCode, resp.Header.Get("Location"))
		}
	})
	t.Run("an htmx request is told to redirect", func(t *testing.T) {
		app := googleCallbackApp(t, idp, false)
		cookie, state := startGoogleLogin(t, app)
		resp, _ := callback(t, app, cookie, "state="+state+"&code=ok", map[string]string{"HX-Request": "true"})
		if resp.StatusCode != 200 || resp.Header.Get("HX-Redirect") != "/account" {
			t.Errorf("got %d %q", resp.StatusCode, resp.Header.Get("HX-Redirect"))
		}
	})
	t.Run("the state works once", func(t *testing.T) {
		app := googleCallbackApp(t, idp, false)
		cookie, state := startGoogleLogin(t, app)
		callback(t, app, cookie, "state="+state+"&code=ok", nil)
		resp, body := callback(t, app, cookie, "state="+state+"&code=ok", nil)
		if resp.StatusCode != 200 || !strings.HasPrefix(body, "login:") {
			t.Errorf("a replayed state must fail, got %d %q", resp.StatusCode, body)
		}
	})
}
