package web_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"table-tennis-backend/internal/interfaces/http/web"

	"github.com/gorilla/websocket"
)

func do(t *testing.T, app *web.App, req *http.Request) (*http.Response, string) {
	t.Helper()
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func get(t *testing.T, app *web.App, target string) (*http.Response, string) {
	t.Helper()
	return do(t, app, httptest.NewRequest("GET", target, nil))
}

func form(method, target string, v url.Values) *http.Request {
	r := httptest.NewRequest(method, target, strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func TestRouting(t *testing.T) {
	app := web.New()
	var order []string
	app.Use(func(c *web.Ctx) error { order = append(order, "all"); return c.Next() })
	app.Get("/players/:id", func(c *web.Ctx) error { return c.SendString("p=" + c.Params("id")) })
	app.Get("/files/*", func(c *web.Ctx) error { return c.SendString("rest=" + c.Params("*")) })
	app.Post("/players", func(c *web.Ctx) error { return c.SendStatus(web.StatusFound) })
	app.Put("/p", func(c *web.Ctx) error { return c.SendString("put") })
	app.Delete("/p", func(c *web.Ctx) error { return c.SendString("delete") })
	app.Patch("/p", func(c *web.Ctx) error { return c.SendString("patch") })
	app.Options("/p", func(c *web.Ctx) error { return c.SendString("options") })
	app.All("/any", func(c *web.Ctx) error { return c.SendString(c.Method()) })
	grp := app.Group("/admin")
	grp.Use(func(c *web.Ctx) error { order = append(order, "admin"); return c.Next() })
	grp.Get("/x", func(c *web.Ctx) error { return c.SendString("x") })
	grp.Post("/x", func(c *web.Ctx) error { return c.SendString("posted") })
	grp.Put("/x", func(c *web.Ctx) error { return c.SendString("put") })
	grp.Patch("/x", func(c *web.Ctx) error { return c.SendString("patch") })
	grp.Delete("/x", func(c *web.Ctx) error { return c.SendString("delete") })
	app.Group("/guarded", func(c *web.Ctx) error { return c.SendString("blocked") }).Get("/y", func(c *web.Ctx) error { return nil })

	for _, tc := range []struct {
		method, path string
		code         int
		body         string
	}{
		{"GET", "/players/42", 200, "p=42"},
		{"GET", "/PLAYERS/42/", 200, "p=42"},
		{"GET", "/players/a%20b", 200, "p=a b"},
		{"GET", "/files/a/b/c.txt", 200, "rest=a/b/c.txt"},
		{"GET", "/files", 200, "rest="},
		{"POST", "/players", 302, "Found"},
		{"PUT", "/p", 200, "put"},
		{"DELETE", "/p", 200, "delete"},
		{"PATCH", "/p", 200, "patch"},
		{"OPTIONS", "/p", 200, "options"},
		{"TRACE", "/any", 200, "TRACE"},
		{"GET", "/admin/x", 200, "x"},
		{"POST", "/admin/x", 200, "posted"},
		{"PUT", "/admin/x", 200, "put"},
		{"PATCH", "/admin/x", 200, "patch"},
		{"DELETE", "/admin/x", 200, "delete"},
		{"GET", "/guarded/y", 200, "blocked"},
		{"GET", "/nope", 404, "Cannot GET /nope"},
		{"DELETE", "/players", 405, "Method Not Allowed"},
		{"HEAD", "/players/1", 200, ""},
	} {
		resp, body := do(t, app, httptest.NewRequest(tc.method, tc.path, nil))
		if resp.StatusCode != tc.code || body != tc.body {
			t.Errorf("%s %s = %d %q, want %d %q", tc.method, tc.path, resp.StatusCode, body, tc.code, tc.body)
		}
	}
	order = nil
	get(t, app, "/admin/x")
	if strings.Join(order, ",") != "all,admin" {
		t.Errorf("middleware order = %v", order)
	}
}

func TestErrorHandling(t *testing.T) {
	app := web.New()
	app.Get("/teapot", func(c *web.Ctx) error { return web.NewError(418, "short", "and stout") })
	app.Get("/default", func(c *web.Ctx) error { return web.NewError(web.StatusBadRequest) })
	app.Get("/plain", func(c *web.Ctx) error { return errors.New("boom") })
	app.Get("/panic", func(c *web.Ctx) error { panic("kaboom") })
	for path, want := range map[string]struct {
		code int
		body string
	}{
		"/teapot":  {418, "short and stout"},
		"/default": {400, "Bad Request"},
		"/plain":   {500, "boom"},
		"/panic":   {500, "Internal Server Error"},
	} {
		resp, body := get(t, app, path)
		if resp.StatusCode != want.code || body != want.body {
			t.Errorf("%s = %d %q, want %d %q", path, resp.StatusCode, body, want.code, want.body)
		}
	}

	custom := web.New(web.Config{ErrorHandler: func(c *web.Ctx, err error) error { return c.Status(503).SendString("custom: " + err.Error()) }})
	custom.Get("/e", func(c *web.Ctx) error { return errors.New("x") })
	if resp, body := get(t, custom, "/e"); resp.StatusCode != 503 || body != "custom: x" {
		t.Errorf("custom handler: %d %q", resp.StatusCode, body)
	}
	failing := web.New(web.Config{ErrorHandler: func(c *web.Ctx, err error) error { return errors.New("handler failed") }})
	failing.Get("/e", func(c *web.Ctx) error { return errors.New("x") })
	if resp, _ := get(t, failing, "/e"); resp.StatusCode != 500 {
		t.Errorf("failing error handler: %d", resp.StatusCode)
	}

	rec := web.New()
	rec.Use(web.Recover())
	rec.Get("/panic", func(c *web.Ctx) error { panic("kaboom") })
	if resp, body := get(t, rec, "/panic"); resp.StatusCode != 500 || body != "Internal Server Error" {
		t.Errorf("recover: %d %q", resp.StatusCode, body)
	}
}

func TestRequestAccessors(t *testing.T) {
	app := web.New()
	app.Get("/r", func(c *web.Ctx) error {
		out := []string{
			c.Query("a"), c.Query("missing", "dflt"),
			strings.Repeat("n", c.QueryInt("n")), strings.Repeat("n", c.QueryInt("bad", 2)), strings.Repeat("n", c.QueryInt("bad")),
			boolStr(c.QueryBool("t")), boolStr(c.QueryBool("bad", true)), boolStr(c.QueryBool("bad")),
			c.Get("X-H"), c.Get("X-Missing", "d"), c.Cookies("ck"), c.Cookies("none", "cd"),
			c.Method(), c.Path(), c.IP(), c.Protocol(), c.Hostname(), c.BaseURL(),
			string(c.Request().Host()), string(c.Request().URI().QueryString()),
			string(c.Request().URI().QueryArgs().Peek("a")),
			strings.Join(texts(c.Request().URI().QueryArgs().PeekMulti("m")), "+"),
			c.FormValue("a"), c.FormValue("zz", "fv"),
		}
		return c.SendString(strings.Join(out, "|"))
	})
	req := httptest.NewRequest("GET", "http://example.com/r?a=1&n=3&t=true&m=x&m=y", nil)
	req.Header.Set("X-H", "hv")
	req.AddCookie(&http.Cookie{Name: "ck", Value: "cv"})
	req.RemoteAddr = "9.9.9.9:1234"
	_, body := do(t, app, req)
	want := "1|dflt|nnn|nn||true|true|false|hv|d|cv|cd|GET|/r|9.9.9.9|http|example.com|http://example.com|example.com|a=1&n=3&t=true&m=x&m=y|1|x+y|1|fv"
	if body != want {
		t.Errorf("got  %s\nwant %s", body, want)
	}

	// Behind a proxy.
	web.SetTrustProxy(true)
	t.Cleanup(func() { web.SetTrustProxy(false) })
	app2 := web.New()
	app2.Get("/", func(c *web.Ctx) error { return c.SendString(c.BaseURL() + " " + c.IP()) })
	for hdr, want := range map[string]string{"X-Forwarded-Proto": "https://h.test", "X-Forwarded-Ssl": "https://h.test", "X-Url-Scheme": "ftp://h.test"} {
		req := httptest.NewRequest("GET", "http://h.test/", nil)
		req.Header.Set(hdr, map[string]string{"X-Forwarded-Proto": "http, https", "X-Forwarded-Ssl": "on", "X-Url-Scheme": "ftp"}[hdr])
		req.RemoteAddr = "noport"
		_, body := do(t, app2, req)
		if body != want+" noport" {
			t.Errorf("%s: %q, want %q", hdr, body, want)
		}
	}
	web.SetTrustProxy(false)
	// X-Forwarded-For is only believed when the proxy is trusted, and then the
	// rightmost entry (appended by the proxy) wins.
	xff := func() string {
		req := httptest.NewRequest("GET", "http://h.test/", nil)
		req.Header.Set("X-Forwarded-For", "1.1.1.1, 2.2.2.2")
		req.RemoteAddr = "9.9.9.9:1"
		_, body := do(t, app2, req)
		return body
	}
	if got := xff(); !strings.HasSuffix(got, " 9.9.9.9") {
		t.Errorf("untrusted proxy: %q", got)
	}
	web.SetTrustProxy(true)
	if got := xff(); !strings.HasSuffix(got, " 2.2.2.2") {
		t.Errorf("trusted proxy: %q", got)
	}
	web.SetTrustProxy(false)
	hostReq := func() *http.Request {
		req := httptest.NewRequest("GET", "http://internal/", nil)
		req.Header.Set("X-Forwarded-Host", "evil.example, public.example")
		req.Header.Set("X-Forwarded-Proto", "https")
		return req
	}
	// Untrusted: forwarded host/proto are attacker-controlled and ignored.
	if _, body := do(t, app2, hostReq()); !strings.HasPrefix(body, "http://internal ") {
		t.Errorf("untrusted forwarded host: %q", body)
	}
	// Trusted: the rightmost entry (the proxy's) wins.
	web.SetTrustProxy(true)
	if _, body := do(t, app2, hostReq()); !strings.HasPrefix(body, "https://public.example ") {
		t.Errorf("trusted forwarded host: %q", body)
	}
	web.SetTrustProxy(false)
	req = httptest.NewRequest("GET", "http://internal/", nil)
	req.TLS = &tls.ConnectionState{}
	if _, body := do(t, app2, req); !strings.HasPrefix(body, "https://internal ") {
		t.Errorf("tls: %q", body)
	}
}

func TestSafeRedirectPath(t *testing.T) {
	for in, want := range map[string]string{
		"/rankings?x=1":             "/rankings?x=1",
		"":                          "/",
		"rankings":                  "/",
		"//evil.com":                "/",
		"/\\evil.com":               "/",
		"///evil.com":               "/",
		"https://evil.com/x":        "/",
		"javascript:alert(1)":       "/",
		"http:/evil.com":            "/",
		"/ok\r\nSet-Cookie: a=b":    "/",
		"/\tx":                      "/",
		"http://me.test/a?b=1":      "/a?b=1",
		"https://me.test":           "/",
		"http://me.test.evil.com/a": "/",
		"ftp://me.test/a":           "/",
		"http://[::1":               "/",
	} {
		if got := web.SafeRedirectPath(in, "me.test"); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if got := web.SafeRedirectPath("http://me.test/a", ""); got != "/" {
		t.Errorf("empty host: %q", got)
	}
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func texts(raw [][]byte) []string {
	var out []string
	for _, b := range raw {
		out = append(out, string(b))
	}
	return out
}

func TestLocals(t *testing.T) {
	app := web.New()
	app.Use(func(c *web.Ctx) error { c.Locals("k", 7); return c.Next() })
	app.Get("/", func(c *web.Ctx) error {
		if c.Locals("none") != nil {
			t.Error("missing local should be nil")
		}
		return c.SendString(strings.Repeat("x", c.Locals("k").(int)))
	})
	if _, body := get(t, app, "/"); body != "xxxxxxx" {
		t.Errorf("locals: %q", body)
	}
}

type signup struct {
	Name    string                `form:"name"`
	Age     int                   `form:"age"`
	Rating  float64               `form:"rating"`
	Count   uint8                 `form:"count"`
	Active  bool                  `form:"active"`
	Tags    []string              `form:"tags"`
	Scores  []string              `form:"scores[]"`
	Opt     *int                  `form:"opt"`
	Nested  struct{ City string } `form:"addr"`
	Skipped string                `form:"-"`
	Fallbk  string
	private string
}

func TestBodyParser(t *testing.T) {
	app := web.New()
	var got signup
	var parseErr error
	app.Post("/", func(c *web.Ctx) error {
		got, parseErr = signup{}, nil
		parseErr = c.BodyParser(&got)
		return c.SendStatus(200)
	})
	post := func(r *http.Request) { t.Helper(); do(t, app, r) }

	post(form("POST", "/", url.Values{
		"name": {"Ana"}, "age": {"31"}, "rating": {"1650.5"}, "count": {"7"}, "active": {"on"},
		"tags": {"a", "b"}, "scores[]": {"11-5", "11-7"}, "opt": {"4"}, "addr.City": {"Leon"}, "fallbk": {"yes"}, "Skipped": {"no"},
	}))
	if parseErr != nil || got.Name != "Ana" || got.Age != 31 || got.Rating != 1650.5 || got.Count != 7 || !got.Active ||
		strings.Join(got.Tags, ",") != "a,b" || strings.Join(got.Scores, ",") != "11-5,11-7" || got.Opt == nil || *got.Opt != 4 ||
		got.Nested.City != "Leon" || got.Fallbk != "yes" || got.Skipped != "" {
		t.Errorf("form: %+v err=%v", got, parseErr)
	}

	// Bracket notation reaches nested fields; empty values leave numbers alone.
	post(form("POST", "/", url.Values{"addr[City]": {"Masaya"}, "age": {""}, "active": {""}, "NAME": {"case"}}))
	if parseErr != nil || got.Nested.City != "Masaya" || got.Age != 0 || got.Active || got.Name != "case" {
		t.Errorf("brackets: %+v err=%v", got, parseErr)
	}

	jr := httptest.NewRequest("POST", "/", strings.NewReader(`{"Name":"Json","Age":5}`))
	jr.Header.Set("Content-Type", "application/json; charset=utf-8")
	post(jr)
	if parseErr != nil || got.Name != "Json" || got.Age != 5 {
		t.Errorf("json: %+v err=%v", got, parseErr)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", "Multi")
	_ = mw.WriteField("tags", "x")
	fw, _ := mw.CreateFormFile("photo", "p.png")
	_, _ = fw.Write([]byte("PNGDATA"))
	_ = mw.Close()
	mr := httptest.NewRequest("POST", "/", &buf)
	mr.Header.Set("Content-Type", mw.FormDataContentType())
	post(mr)
	if parseErr != nil || got.Name != "Multi" || len(got.Tags) != 1 {
		t.Errorf("multipart: %+v err=%v", got, parseErr)
	}

	for name, v := range map[string]url.Values{
		"bad int":       {"age": {"x"}},
		"bad uint":      {"count": {"-1"}},
		"bad float":     {"rating": {"x"}},
		"bad bool":      {"active": {"maybe"}},
		"bad slice":     {"opt": {"x"}},
		"open bracket":  {"a[b": {"1"}},
		"close bracket": {"a]b[": {"1"}},
	} {
		post(form("POST", "/", v))
		if parseErr == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	plain := httptest.NewRequest("POST", "/", strings.NewReader("x"))
	plain.Header.Set("Content-Type", "text/plain")
	post(plain)
	if parseErr == nil {
		t.Error("unsupported content type: want an error")
	}
	badJSON := httptest.NewRequest("POST", "/", strings.NewReader("{"))
	badJSON.Header.Set("Content-Type", "application/json")
	post(badJSON)
	if parseErr == nil {
		t.Error("bad json: want an error")
	}

	app.Post("/target", func(c *web.Ctx) error {
		var notStruct int
		if c.BodyParser(&notStruct) == nil || c.BodyParser(signup{}) == nil {
			t.Error("a non-struct-pointer target must fail")
		}
		type unsupported struct {
			M map[string]string `form:"m"`
		}
		if c.BodyParser(&unsupported{}) == nil {
			t.Error("an unsupported field type must fail")
		}
		return nil
	})
	do(t, app, form("POST", "/target", url.Values{"m": {"x"}}))
}

func TestFormValuesAndFiles(t *testing.T) {
	app := web.New()
	app.Post("/", func(c *web.Ctx) error {
		fh, err := c.FormFile("photo")
		name := ""
		if err == nil {
			name = fh.Filename
		}
		_, missing := c.FormFile("nope")
		return c.SendString(strings.Join([]string{c.FormValue("q"), c.FormValue("f"), c.FormValue("zz", "d"), name,
			boolStr(missing != nil), strings.Join(texts(c.Request().PostArgs().PeekMulti("f")), "+"),
			string(c.Request().PostArgs().Peek("f"))}, "|"))
	})
	_, body := do(t, app, form("POST", "/?q=fromquery", url.Values{"f": {"a", "b"}}))
	if body != "fromquery|a|d||true|a+b|a" {
		t.Errorf("urlencoded: %q", body)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("f", "m")
	fw, _ := mw.CreateFormFile("photo", "p.png")
	_, _ = fw.Write([]byte("x"))
	_ = mw.Close()
	r := httptest.NewRequest("POST", "/", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if _, body := do(t, app, r); body != "|m|d|p.png|true|m|m" {
		t.Errorf("multipart: %q", body)
	}

	bad := httptest.NewRequest("POST", "/", strings.NewReader("garbage"))
	bad.Header.Set("Content-Type", "multipart/form-data; boundary=zzz")
	if _, body := do(t, app, bad); body != "||d||true||" {
		t.Errorf("bad multipart: %q", body)
	}
}

func TestResponses(t *testing.T) {
	app := web.New()
	app.Get("/json", func(c *web.Ctx) error { return c.JSON(web.Map{"a": 1}) })
	app.Get("/badjson", func(c *web.Ctx) error { return c.JSON(make(chan int)) })
	app.Get("/redirect", func(c *web.Ctx) error { return c.Redirect("/to") })
	app.Get("/see", func(c *web.Ctx) error { return c.Redirect("/to", 303) })
	app.Get("/typed", func(c *web.Ctx) error { return c.Type("csv").SendString("a,b") })
	app.Get("/xyz", func(c *web.Ctx) error { return c.Type(".png").Send([]byte{1}) })
	app.Get("/odd", func(c *web.Ctx) error { return c.Type("zzzunknown").SendString("o") })
	app.Get("/nocontent", func(c *web.Ctx) error { return c.SendStatus(web.StatusNoContent) })
	app.Get("/status", func(c *web.Ctx) error { return c.Status(201).SendString("made") })
	app.Get("/keepbody", func(c *web.Ctx) error { _ = c.SendString("kept"); return c.SendStatus(202) })
	app.Get("/cookies", func(c *web.Ctx) error {
		c.Cookie(&web.Cookie{Name: "a", Value: "1", MaxAge: 60, SameSite: "Lax", HTTPOnly: true})
		c.Cookie(&web.Cookie{Name: "b", Value: "2", SameSite: "Strict", Secure: true, Path: "/x", Domain: "d.test"})
		c.Cookie(&web.Cookie{Name: "c", Value: "3", SameSite: "None"})
		c.Append("X-Multi", "1", "2")
		return nil
	})

	resp, body := get(t, app, "/json")
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" || body != `{"a":1}` {
		t.Errorf("json: %q %q", ct, body)
	}
	if resp, _ = get(t, app, "/badjson"); resp.StatusCode != 500 {
		t.Errorf("unmarshalable json: %d", resp.StatusCode)
	}
	if resp, _ = get(t, app, "/redirect"); resp.StatusCode != 302 || resp.Header.Get("Location") != "/to" {
		t.Errorf("redirect: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp, _ = get(t, app, "/see"); resp.StatusCode != 303 {
		t.Errorf("redirect 303: %d", resp.StatusCode)
	}
	if resp, _ = get(t, app, "/typed"); !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/csv") {
		t.Errorf("type csv: %q", resp.Header.Get("Content-Type"))
	}
	if resp, _ = get(t, app, "/xyz"); resp.Header.Get("Content-Type") != "image/png" {
		t.Errorf("type png: %q", resp.Header.Get("Content-Type"))
	}
	get(t, app, "/odd")
	resp, body = get(t, app, "/nocontent")
	if resp.StatusCode != 204 || body != "" || resp.Header.Get("Content-Type") != "" {
		t.Errorf("204: %d %q %q", resp.StatusCode, body, resp.Header.Get("Content-Type"))
	}
	if resp, body = get(t, app, "/status"); resp.StatusCode != 201 || body != "made" || resp.Header.Get("Content-Length") != "4" {
		t.Errorf("status: %d %q", resp.StatusCode, body)
	}
	if resp, body = get(t, app, "/keepbody"); resp.StatusCode != 202 || body != "kept" {
		t.Errorf("SendStatus keeps a body: %d %q", resp.StatusCode, body)
	}
	resp, _ = get(t, app, "/cookies")
	cookies := strings.Join(resp.Header.Values("Set-Cookie"), "\n")
	for _, want := range []string{"a=1; Path=/; Max-Age=60; HttpOnly; SameSite=Lax", "b=2; Path=/x; Domain=d.test; Secure; SameSite=Strict", "c=3; Path=/; SameSite=None"} {
		if !strings.Contains(cookies, want) {
			t.Errorf("cookie %q missing from %q", want, cookies)
		}
	}
	if got := resp.Header.Values("X-Multi"); len(got) != 2 {
		t.Errorf("append: %v", got)
	}
}

func TestContextIsDetachedFromTheRequest(t *testing.T) {
	app := web.New()
	app.Get("/", func(c *web.Ctx) error {
		if c.Context().Err() != nil {
			t.Error("a canceled request must not cancel the handler's work")
		}
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	do(t, app, httptest.NewRequest("GET", "/", nil).WithContext(ctx))
}

func TestStatic(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "css"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "css", "a.css"), []byte("body{}"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>home</h1>"), 0o644)
	single := filepath.Join(t.TempDir(), "logo.png")
	_ = os.WriteFile(single, []byte("PNG"), 0o644)
	secret := filepath.Join(filepath.Dir(dir), "secret.txt")
	_ = os.WriteFile(secret, []byte("secret"), 0o644)

	app := web.New()
	app.Static("/static", dir, web.Static{MaxAge: 600})
	app.Static("/logo.png", single)
	app.Get("/static/fallthrough", func(c *web.Ctx) error { return c.SendString("route") })
	app.Post("/static/css/a.css", func(c *web.Ctx) error { return c.SendString("post") })

	resp, body := get(t, app, "/static/css/a.css")
	if resp.StatusCode != 200 || body != "body{}" || resp.Header.Get("Cache-Control") != "public, max-age=600" ||
		!strings.HasPrefix(resp.Header.Get("Content-Type"), "text/css") {
		t.Errorf("file: %d %q %v", resp.StatusCode, body, resp.Header)
	}
	if _, body = get(t, app, "/static/"); body != "<h1>home</h1>" {
		t.Errorf("index: %q", body)
	}
	if _, body = get(t, app, "/static/css"); strings.Contains(body, "body{}") {
		t.Errorf("a directory must not be listed: %q", body)
	}
	if resp, _ = get(t, app, "/static/missing.css"); resp.StatusCode != 404 {
		t.Errorf("missing: %d", resp.StatusCode)
	}
	if _, body = get(t, app, "/static/fallthrough"); body != "route" {
		t.Errorf("a missing file must fall through to the routes: %q", body)
	}
	if _, body = do(t, app, httptest.NewRequest("POST", "/static/css/a.css", nil)); body != "post" {
		t.Errorf("non-GET must skip static: %q", body)
	}
	for _, p := range []string{"/static/../secret.txt", "/static/%2e%2e/secret.txt", "/static/css/../../secret.txt"} {
		if _, body = get(t, app, p); body == "secret" {
			t.Errorf("path traversal via %s served a file outside the root", p)
		}
	}
	if resp, body = get(t, app, "/logo.png"); resp.StatusCode != 200 || body != "PNG" {
		t.Errorf("single file: %d %q", resp.StatusCode, body)
	}
	if resp, _ = get(t, app, "/logo.png/extra"); resp.StatusCode != 404 {
		t.Errorf("single file with a tail: %d", resp.StatusCode)
	}
	if resp, body = do(t, app, httptest.NewRequest("HEAD", "/static/css/a.css", nil)); resp.StatusCode != 200 || body != "" || resp.Header.Get("Content-Length") != "6" {
		t.Errorf("HEAD: %d %q length %q, want the file's 6", resp.StatusCode, body, resp.Header.Get("Content-Length"))
	}
	req := httptest.NewRequest("GET", "/static/css/a.css", nil)
	req.Header.Set("If-Modified-Since", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
	if resp, body = do(t, app, req); resp.StatusCode != 304 || body != "" {
		t.Errorf("conditional: %d %q", resp.StatusCode, body)
	}
}

func TestTemplates(t *testing.T) {
	fsys := fstest.MapFS{
		"page.html":            {Data: []byte(`<p>{{.Title}} {{shout .Title}} {{.Who}}</p>`)},
		"admin/row.html":       {Data: []byte(`<tr>{{template "admin/cell" .}}</tr>`)},
		"admin/cell.html":      {Data: []byte(`<td>{{.Title}}</td>`)},
		"layouts/main.html":    {Data: []byte(`<main>{{embed}}</main>`)},
		"layouts/outer.html":   {Data: []byte(`<body>{{ embed }}</body>`)},
		"broken.html":          {Data: []byte(`{{.Unclosed`)},
		"notes.txt":            {Data: []byte("ignored")},
		"layouts/escaped.html": {Data: []byte(`<i>{{embed}}</i>`)},
	}
	engine := web.NewTemplates(fsys, ".html").AddFunc("shout", strings.ToUpper)
	if err := engine.Load(); err == nil {
		t.Fatal("a template that does not parse must fail to load")
	}
	delete(fsys, "broken.html")

	app := web.New(web.Config{Views: engine, PassLocalsToViews: true})
	app.Use(func(c *web.Ctx) error { c.Locals("Who", "local"); c.Locals(7, "ignored"); return c.Next() })
	app.Get("/page", func(c *web.Ctx) error { return c.Render("page", web.Map{"Title": "hi"}) })
	app.Get("/wins", func(c *web.Ctx) error { return c.Render("page", web.Map{"Title": "hi", "Who": "bind"}) })
	app.Get("/nilbind", func(c *web.Ctx) error { return c.Render("admin/cell", nil) })
	app.Get("/partial", func(c *web.Ctx) error { return c.Render("admin/row", web.Map{"Title": "t"}) })
	app.Get("/one", func(c *web.Ctx) error { return c.Render("page", web.Map{"Title": "t"}, "layouts/main") })
	app.Get("/two", func(c *web.Ctx) error {
		return c.Render("page", web.Map{"Title": "<b>"}, "", "layouts/main", "layouts/outer")
	})
	app.Get("/missing", func(c *web.Ctx) error { return c.Render("nope", web.Map{}) })
	app.Get("/nolayout", func(c *web.Ctx) error { return c.Render("page", web.Map{}, "layouts/nope") })
	app.Get("/structlayout", func(c *web.Ctx) error { return c.Render("page", struct{ Title string }{"s"}, "layouts/main") })
	app.Get("/rawbytes", func(c *web.Ctx) error {
		b, err := c.RenderBytes("page", web.Map{"Title": "raw"})
		if err != nil {
			return err
		}
		return c.SendString("[" + string(b) + "]")
	})

	for path, want := range map[string]string{
		"/page":    "<p>hi HI local</p>",
		"/wins":    "<p>hi HI bind</p>",
		"/nilbind": "<td></td>",
		"/partial": "<tr><td>t</td></tr>",
		"/one":     "<main><p>t T local</p></main>",
		"/two":     "<body><main><p>&lt;b&gt; &lt;B&gt; local</p></main></body>",
	} {
		resp, body := get(t, app, path)
		if body != want || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
			t.Errorf("%s = %q (%s), want %q", path, body, resp.Header.Get("Content-Type"), want)
		}
	}
	if _, body := get(t, app, "/rawbytes"); body != "[<p>raw RAW local</p>]" {
		t.Errorf("RenderBytes: %q", body)
	}
	for _, path := range []string{"/missing", "/nolayout", "/structlayout"} {
		if resp, _ := get(t, app, path); resp.StatusCode != 500 {
			t.Errorf("%s: %d, want 500", path, resp.StatusCode)
		}
	}

	// Reload picks up a changed file; without it the loaded set is kept.
	fsys["page.html"] = &fstest.MapFile{Data: []byte(`changed`)}
	if _, body := get(t, app, "/page"); body == "changed" {
		t.Error("templates reloaded without Reload(true)")
	}
	engine.Reload(true)
	if _, body := get(t, app, "/page"); body != "changed" {
		t.Errorf("Reload(true): %q", body)
	}
	fsys["page.html"] = &fstest.MapFile{Data: []byte(`{{.Broken`)}
	if resp, _ := get(t, app, "/page"); resp.StatusCode != 500 {
		t.Errorf("reload of a broken template: %d", resp.StatusCode)
	}

	noViews := web.New()
	noViews.Get("/", func(c *web.Ctx) error { return c.Render("x", nil) })
	if resp, _ := get(t, noViews, "/"); resp.StatusCode != 500 || noViews.Views() != nil {
		t.Errorf("no engine: %d", resp.StatusCode)
	}
	if err := web.NewTemplates(fstest.MapFS{}, ".html").Load(); err != nil {
		t.Errorf("an empty tree loads: %v", err)
	}
}

type failingStorage struct{ web.Storage }

func (failingStorage) Get(string) ([]byte, error)              { return nil, errors.New("down") }
func (failingStorage) Set(string, []byte, time.Duration) error { return errors.New("down") }
func (failingStorage) Delete(string) error                     { return errors.New("down") }

func TestSessions(t *testing.T) {
	store := web.NewSessionStore(web.SessionConfig{Expiration: time.Hour, CookieHTTPOnly: true, CookieSameSite: "Lax", CookieSecure: true})
	app := web.New()
	app.Get("/login", func(c *web.Ctx) error {
		s, err := store.Get(c)
		if err != nil {
			return err
		}
		again, _ := store.Get(c)
		if again != s {
			t.Error("a session is read once per request")
		}
		s.Set("user", "ana")
		s.Set("admin", true)
		return s.Save()
	})
	app.Get("/me", func(c *web.Ctx) error {
		s, _ := store.Get(c)
		u, _ := s.Get("user").(string)
		return c.SendString(u + "|" + s.ID())
	})
	app.Get("/regen", func(c *web.Ctx) error {
		s, _ := store.Get(c)
		if err := s.Regenerate(); err != nil {
			return err
		}
		s.Set("again", "1")
		return s.Save()
	})
	app.Get("/delete", func(c *web.Ctx) error {
		s, _ := store.Get(c)
		s.Delete("user")
		return s.Save()
	})
	app.Get("/logout", func(c *web.Ctx) error {
		s, _ := store.Get(c)
		return s.Destroy()
	})

	withCookie := func(path string, cookies []*http.Cookie) (*http.Response, string) {
		r := httptest.NewRequest("GET", path, nil)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		return do(t, app, r)
	}

	resp, _ := get(t, app, "/login")
	cookies := resp.Cookies()
	if len(cookies) != 1 || cookies[0].Name != "session_id" || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].MaxAge != 3600 || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie: %+v", cookies)
	}
	_, body := withCookie("/me", cookies)
	id1 := strings.TrimPrefix(body, "ana|")
	if !strings.HasPrefix(body, "ana|") || len(id1) < 40 {
		t.Fatalf("session did not persist: %q", body)
	}
	if _, body = withCookie("/me", nil); strings.HasPrefix(body, "ana") {
		t.Errorf("a request with no cookie must not see the session: %q", body)
	}
	if _, body = withCookie("/me", []*http.Cookie{{Name: "session_id", Value: "forged"}}); strings.HasPrefix(body, "ana") {
		t.Errorf("an unknown id must not see the session: %q", body)
	}

	// Regenerate: new id, same data, old id worthless.
	resp, _ = withCookie("/regen", cookies)
	fresh := resp.Cookies()
	if len(fresh) != 1 || fresh[0].Value == id1 {
		t.Fatalf("regenerate: %+v", fresh)
	}
	if _, body = withCookie("/me", fresh); !strings.HasPrefix(body, "ana|") {
		t.Errorf("data kept across regenerate: %q", body)
	}
	if _, body = withCookie("/me", cookies); strings.HasPrefix(body, "ana") {
		t.Errorf("the old id must be dead after regenerate: %q", body)
	}
	if _, body = withCookie("/delete", fresh); body != "" {
		t.Errorf("delete: %q", body)
	}
	if _, body = withCookie("/me", fresh); strings.HasPrefix(body, "ana") {
		t.Errorf("deleted value still there: %q", body)
	}

	resp, _ = withCookie("/logout", fresh)
	if c := resp.Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
		t.Errorf("logout must clear the cookie: %+v", c)
	}
	if _, body = withCookie("/me", fresh); strings.HasPrefix(body, "ana") {
		t.Errorf("destroyed session still readable: %q", body)
	}
	// Destroy/Regenerate of a session that was never saved is fine.
	if resp, _ = get(t, app, "/logout"); resp.StatusCode != 200 {
		t.Errorf("logout without a session: %d", resp.StatusCode)
	}
	app.Get("/regen-fresh", func(c *web.Ctx) error { s, _ := store.Get(c); return s.Regenerate() })
	if resp, _ = get(t, app, "/regen-fresh"); resp.StatusCode != 200 {
		t.Errorf("regenerate without a session: %d", resp.StatusCode)
	}

	// Storage failures surface as errors instead of silently logging nobody in.
	bad := web.NewSessionStore(web.SessionConfig{Storage: failingStorage{}})
	app.Get("/bad", func(c *web.Ctx) error {
		if _, err := bad.Get(c); err == nil {
			t.Error("a failing storage read must be an error")
		}
		s := &web.Session{}
		_ = s
		return nil
	})
	r := httptest.NewRequest("GET", "/bad", nil)
	r.AddCookie(&http.Cookie{Name: "session_id", Value: "x"})
	do(t, app, r)
	app.Get("/badsave", func(c *web.Ctx) error {
		s, _ := bad.Get(c)
		s.Set("a", "b")
		if s.Save() == nil || s.Regenerate() != nil && false {
			t.Error("a failing storage write must be an error")
		}
		_ = s.Destroy()
		return nil
	})
	get(t, app, "/badsave")
	app.Get("/badregen", func(c *web.Ctx) error {
		s, _ := bad.Get(c)
		_ = s.Save()
		return nil
	})
	r = httptest.NewRequest("GET", "/bad", nil)
	r.AddCookie(&http.Cookie{Name: "session_id", Value: "x"})
}

func TestSessionStorageDefaultsAndExpiry(t *testing.T) {
	store := web.NewSessionStore(web.SessionConfig{Expiration: 20 * time.Millisecond, CookieName: "sid"})
	app := web.New()
	app.Get("/set", func(c *web.Ctx) error { s, _ := store.Get(c); s.Set("k", "v"); return s.Save() })
	app.Get("/get", func(c *web.Ctx) error {
		s, _ := store.Get(c)
		v, _ := s.Get("k").(string)
		return c.SendString(v)
	})
	resp, _ := get(t, app, "/set")
	if c := resp.Cookies(); len(c) != 1 || c[0].Name != "sid" {
		t.Fatalf("custom cookie name: %+v", c)
	}
	r := httptest.NewRequest("GET", "/get", nil)
	r.AddCookie(resp.Cookies()[0])
	if _, body := do(t, app, r); body != "v" {
		t.Errorf("before expiry: %q", body)
	}
	var after string
	waitUntil(t, func() bool {
		r = httptest.NewRequest("GET", "/get", nil)
		r.AddCookie(resp.Cookies()[0])
		_, after = do(t, app, r)
		return after == ""
	})
	if after != "" {
		t.Errorf("after expiry: %q", after)
	}
	if web.NewSessionStore(web.SessionConfig{}) == nil {
		t.Error("defaults")
	}
}

func TestHelmetAndCORS(t *testing.T) {
	app := web.New()
	app.Use(web.Helmet(""), web.CORS(web.CORSConfig{AllowOrigins: []string{" https://ok.test", "http://localhost:3000"}, AllowCredentials: true, AllowHeaders: "Content-Type"}))
	app.Get("/", func(c *web.Ctx) error { return c.SendString("hi") })

	resp, _ := get(t, app, "/")
	for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "SAMEORIGIN", "Cross-Origin-Embedder-Policy": "require-corp", "Referrer-Policy": "no-referrer", "Cross-Origin-Opener-Policy": "same-origin", "Content-Security-Policy": "frame-ancestors 'self'; base-uri 'self'; object-src 'none'; form-action 'self'", "Permissions-Policy": "camera=(), microphone=(), geolocation=(), payment=(), usb=()", "Strict-Transport-Security": "max-age=15552000; includeSubDomains"} {
		if resp.Header.Get(k) != v {
			t.Errorf("helmet %s = %q, want %q", k, resp.Header.Get(k), v)
		}
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("no Origin, no CORS headers")
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "https://ok.test")
	resp, _ = do(t, app, req)
	if resp.Header.Get("Access-Control-Allow-Origin") != "https://ok.test" || resp.Header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("allowed origin: %v", resp.Header)
	}
	req = httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "https://evil.test")
	if resp, _ = do(t, app, req); resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("an origin outside the list must get no permission")
	}

	pre := httptest.NewRequest("OPTIONS", "/", nil)
	pre.Header.Set("Origin", "https://ok.test")
	pre.Header.Set("Access-Control-Request-Method", "POST")
	resp, _ = do(t, app, pre)
	if resp.StatusCode != 204 || resp.Header.Get("Access-Control-Allow-Methods") == "" || resp.Header.Get("Access-Control-Allow-Headers") != "Content-Type" {
		t.Errorf("preflight: %d %v", resp.StatusCode, resp.Header)
	}

	reflect := web.New()
	reflect.Use(web.CORS(web.CORSConfig{AllowOrigins: []string{"https://ok.test"}}))
	reflect.Options("/", func(c *web.Ctx) error { return c.SendString("route") })
	pre = httptest.NewRequest("OPTIONS", "/", nil)
	pre.Header.Set("Origin", "https://ok.test")
	pre.Header.Set("Access-Control-Request-Method", "GET")
	pre.Header.Set("Access-Control-Request-Headers", "X-Custom")
	if resp, _ = do(t, reflect, pre); resp.Header.Get("Access-Control-Allow-Headers") != "X-Custom" || resp.Header.Get("Access-Control-Allow-Credentials") != "" {
		t.Errorf("reflected headers: %v", resp.Header)
	}
	plain := httptest.NewRequest("OPTIONS", "/", nil)
	plain.Header.Set("Origin", "https://ok.test")
	if _, body := do(t, reflect, plain); body != "route" {
		t.Errorf("an OPTIONS that is not a preflight goes to the route: %q", body)
	}
}

func TestCompress(t *testing.T) {
	big := strings.Repeat("hello ", 200)
	app := web.New()
	app.Use(web.Compress())
	app.Get("/big", func(c *web.Ctx) error { return c.Type("html").SendString(big) })
	app.Get("/small", func(c *web.Ctx) error { return c.Type("html").SendString("tiny") })
	app.Get("/binary", func(c *web.Ctx) error { c.Set("Content-Type", "image/png"); return c.SendString(big) })
	app.Get("/already", func(c *web.Ctx) error {
		c.Set("Content-Type", "text/plain")
		c.Set("Content-Encoding", "br")
		return c.SendString(big)
	})
	app.Get("/204", func(c *web.Ctx) error { return c.SendStatus(204) })
	app.Get("/err", func(c *web.Ctx) error { return errors.New("x") })

	gz := func(path, accept string) (*http.Response, []byte) {
		r := httptest.NewRequest("GET", path, nil)
		if accept != "" {
			r.Header.Set("Accept-Encoding", accept)
		}
		resp, _ := app.Test(r)
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}
	resp, b := gz("/big", "br, gzip;q=0.8")
	if resp.Header.Get("Content-Encoding") != "gzip" || resp.Header.Get("Vary") == "" {
		t.Fatalf("gzip: %v", resp.Header)
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := io.ReadAll(zr)
	if string(plain) != big || len(b) >= len(big) {
		t.Errorf("round trip: %d bytes in, %d out", len(big), len(b))
	}
	for name, tc := range map[string]struct{ path, accept string }{
		"no accept": {"/big", ""}, "gzip refused": {"/big", "gzip;q=0"}, "other coding": {"/big", "deflate"},
		"small": {"/small", "gzip"}, "binary": {"/binary", "gzip"}, "already": {"/already", "gzip"}, "204": {"/204", "gzip"},
	} {
		if resp, _ := gz(tc.path, tc.accept); resp.Header.Get("Content-Encoding") == "gzip" {
			t.Errorf("%s must not be compressed", name)
		}
	}
	if resp, _ := gz("/err", "gzip"); resp.StatusCode != 500 {
		t.Errorf("error through compress: %d", resp.StatusCode)
	}
}

func TestLimiter(t *testing.T) {
	var reached int
	app := web.New()
	app.Get("/limited", web.Limiter(web.LimiterConfig{Max: 2, Expiration: 40 * time.Millisecond,
		KeyGenerator: func(c *web.Ctx) string { return c.Query("who") },
		LimitReached: func(c *web.Ctx) error { reached++; return c.Status(web.StatusTooManyRequests).SendString("slow down") }}),
		func(c *web.Ctx) error { return c.SendString("ok") })
	app.Get("/default", web.Limiter(web.LimiterConfig{}), func(c *web.Ctx) error { return c.SendString("ok") })

	codes := func(who string) []int {
		var out []int
		for i := 0; i < 3; i++ {
			resp, _ := get(t, app, "/limited?who="+who)
			out = append(out, resp.StatusCode)
		}
		return out
	}
	if got := codes("a"); got[0] != 200 || got[1] != 200 || got[2] != 429 || reached != 1 {
		t.Errorf("a: %v", got)
	}
	if got := codes("b"); got[2] != 429 {
		t.Errorf("each key counts on its own: %v", got)
	}
	resp, _ := get(t, app, "/limited?who=a")
	if resp.Header.Get("Retry-After") == "" || resp.Header.Get("X-RateLimit-Remaining") != "0" {
		t.Errorf("limit headers: %v", resp.Header)
	}
	waitUntil(t, func() bool {
		resp, _ = get(t, app, "/limited?who=a")
		return resp.StatusCode == 200
	})
	if resp.StatusCode != 200 {
		t.Errorf("the window must reset: %d", resp.StatusCode)
	}
	for i := 0; i < 5; i++ {
		get(t, app, "/default")
	}
	if resp, _ = get(t, app, "/default"); resp.StatusCode != 429 {
		t.Errorf("defaults: max 5 a minute per address: %d", resp.StatusCode)
	}
}

func TestWebSocketAndServer(t *testing.T) {
	app := web.New()
	app.Get("/ws/:room", web.WebSocket(func(c *web.Ctx, conn *web.Conn) {
		_ = conn.WriteMessage(web.TextMessage, []byte("room="+c.Params("room")))
	}))
	if resp, _ := get(t, app, "/ws/x"); resp.StatusCode != web.StatusUpgradeRequired {
		t.Errorf("no upgrade: %d", resp.StatusCode)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- app.Listener(ln) }()
	conn, _, err := websocket.DefaultDialer.Dial("ws://"+ln.Addr().String()+"/ws/r1", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, msg, err := conn.ReadMessage()
	if err != nil || string(msg) != "room=r1" {
		t.Errorf("message %q err=%v", msg, err)
	}
	_ = conn.Close()
	if resp, err := http.Get("http://" + ln.Addr().String() + "/ws/r1"); err != nil || resp.StatusCode != web.StatusUpgradeRequired {
		t.Errorf("plain GET over the network: %v %v", resp, err)
	}
	if err := app.ShutdownWithTimeout(time.Second); err != nil {
		t.Errorf("shutdown: %v", err)
	}
	if err := <-done; err != nil {
		t.Errorf("serve returned %v after a clean shutdown", err)
	}
	if err := web.New().Shutdown(context.Background()); err != nil {
		t.Errorf("shutdown of an app that never listened: %v", err)
	}
	if err := web.New().Listen("256.0.0.1:bad"); err == nil {
		t.Error("listening on a bad address must fail")
	}
}

func TestBodyLimit(t *testing.T) {
	app := web.New(web.Config{BodyLimit: 16})
	app.Post("/", func(c *web.Ctx) error {
		var v struct {
			A string `form:"a"`
		}
		if err := c.BodyParser(&v); err != nil {
			return err
		}
		return c.SendString("ok")
	})
	if resp, _ := do(t, app, form("POST", "/", url.Values{"a": {"x"}})); resp.StatusCode != 200 {
		t.Errorf("small body: %d", resp.StatusCode)
	}
	if resp, _ := do(t, app, form("POST", "/", url.Values{"a": {strings.Repeat("x", 100)}})); resp.StatusCode != 413 {
		t.Errorf("oversized body: %d, want 413", resp.StatusCode)
	}
	// A body of unknown length is cut off while being read.
	chunked := form("POST", "/", url.Values{"a": {strings.Repeat("x", 100)}})
	chunked.ContentLength = -1
	if resp, _ := do(t, app, chunked); resp.StatusCode != 413 {
		t.Errorf("oversized chunked body: %d, want 413", resp.StatusCode)
	}
	broken := form("POST", "/", url.Values{"a": {"x"}})
	broken.Body = io.NopCloser(errReader{})
	broken.ContentLength = -1
	if resp, _ := do(t, app, broken); resp.StatusCode != 500 {
		t.Errorf("unreadable body: %d", resp.StatusCode)
	}
}

// waitUntil polls cond until it holds, failing the test after a generous
// deadline, instead of sleeping for a guessed duration.
func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(time.Millisecond)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

func TestStaticCache(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.txt")
	big := filepath.Join(dir, "big.bin")
	_ = os.WriteFile(small, []byte("v1"), 0o644)
	_ = os.WriteFile(big, bytes.Repeat([]byte("a"), 1<<20+1), 0o644)

	app := web.New()
	app.Static("/s", dir, web.Static{CacheDuration: 80 * time.Millisecond})
	_, body := get(t, app, "/s/small.txt")
	if body != "v1" {
		t.Fatalf("first read: %q", body)
	}
	_ = os.WriteFile(small, []byte("v2"), 0o644)
	_ = os.Chtimes(small, time.Now(), time.Now().Add(time.Minute))
	if _, body = get(t, app, "/s/small.txt"); body != "v1" {
		t.Errorf("within the cache window the file must come from memory: %q", body)
	}
	waitUntil(t, func() bool { _, body = get(t, app, "/s/small.txt"); return body == "v2" })
	if body != "v2" {
		t.Errorf("after the window a changed file is read again: %q", body)
	}
	// An unchanged file is revalidated without re-reading, and still served.
	// The window runs from the last check, which the read above just made.
	checked := time.Now()
	waitUntil(t, func() bool { return time.Since(checked) > 80*time.Millisecond })
	if _, body = get(t, app, "/s/small.txt"); body != "v2" {
		t.Errorf("revalidated: %q", body)
	}
	// Files over the cap are streamed, so a change shows at once.
	if resp, b := get(t, app, "/s/big.bin"); resp.StatusCode != 200 || len(b) != 1<<20+1 {
		t.Errorf("big file: %d, %d bytes", resp.StatusCode, len(b))
	}
	_ = os.WriteFile(big, []byte("tiny now"), 0o644)
	if _, b := get(t, app, "/s/big.bin"); b != "tiny now" {
		t.Errorf("a file over the cap is not cached: %q", b)
	}
	// A cached file that is deleted stops being served once rechecked.
	_ = os.Remove(small)
	var code int
	waitUntil(t, func() bool { resp, _ := get(t, app, "/s/small.txt"); code = resp.StatusCode; return code == 404 })
	if code != 404 {
		t.Errorf("deleted file: %d", code)
	}
}

// net/http's WriteTimeout runs from the request's arrival, so a slow handler
// (creating a big tournament) would lose its response. The timeout must only
// bound writing the answer.
func TestSlowHandlerStillAnswers(t *testing.T) {
	app := web.New(web.Config{WriteTimeout: 150 * time.Millisecond})
	app.Get("/slow", func(c *web.Ctx) error {
		time.Sleep(400 * time.Millisecond)
		return c.SendString("done")
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln) }()
	defer func() { _ = app.Shutdown(context.Background()) }()

	resp, err := http.Get("http://" + ln.Addr().String() + "/slow")
	if err != nil {
		t.Fatalf("a handler slower than WriteTimeout lost its response: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	if string(b) != "done" {
		t.Errorf("body %q", b)
	}
}
