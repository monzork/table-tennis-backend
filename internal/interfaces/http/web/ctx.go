package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"iter"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Ctx is one request and its response. The response is buffered and written
// when the handlers are done, so a handler (or middleware after Next) may still
// change headers, status or body after sending.
type Ctx struct {
	app *App
	w   http.ResponseWriter
	r   *http.Request

	idx         int
	route       *route
	hidx        int
	pathMatched bool
	pathSegs    []string
	params      map[string]string

	status   int
	header   http.Header
	body     bytes.Buffer
	hijacked bool

	locals map[any]any
	query  url.Values

	bodyRead bool
	rawBody  []byte
	bodyErr  error
	post     url.Values
	multi    *multipart.Form
}

func newCtx(a *App, w http.ResponseWriter, r *http.Request) *Ctx {
	return &Ctx{app: a, w: w, r: r, header: http.Header{}, pathSegs: splitPath(r.URL.EscapedPath())}
}

// reset drops everything answered so far.
func (c *Ctx) reset() {
	c.status = 0
	c.header = http.Header{}
	c.body.Reset()
}

// flush writes the buffered response.
func (c *Ctx) flush() {
	if c.hijacked {
		return
	}
	h := c.w.Header()
	for k, v := range c.header {
		h[k] = v
	}
	status := c.status
	if status == 0 {
		status = http.StatusOK
	}
	body := c.body.Bytes()
	if len(body) > 0 && h.Get("Content-Type") == "" {
		h.Set("Content-Type", "text/plain; charset=utf-8")
	}
	noBody := status == http.StatusNoContent || status == http.StatusNotModified || status < 200
	if noBody {
		h.Del("Content-Length")
		h.Del("Content-Type")
	} else if c.r.Method != http.MethodHead || len(body) > 0 || h.Get("Content-Length") == "" {
		h.Set("Content-Length", strconv.Itoa(len(body))) // a HEAD answer keeps the length the handler gave
	}
	if c.app.cfg.WriteTimeout > 0 {
		// Not supported by every ResponseWriter (tests); there is then no deadline to set.
		_ = http.NewResponseController(c.w).SetWriteDeadline(time.Now().Add(c.app.cfg.WriteTimeout))
	}
	c.w.WriteHeader(status)
	if !noBody && c.r.Method != http.MethodHead {
		_, _ = c.w.Write(body)
	}
}

// Header, Write and WriteHeader make Ctx an http.ResponseWriter that feeds the
// buffered response, for helpers such as http.ServeContent.
func (c *Ctx) Header() http.Header { return c.header }
func (c *Ctx) Write(p []byte) (int, error) {
	return c.body.Write(p)
}
func (c *Ctx) WriteHeader(code int) { c.status = code }

// Next runs the next handler of the route, then the next matching route.
func (c *Ctx) Next() error {
	c.hidx++
	if c.hidx < len(c.route.handlers) {
		return c.route.handlers[c.hidx](c)
	}
	return c.app.next(c)
}

// App is the app serving the request.
func (c *Ctx) App() *App { return c.app }

// Context is the request's context without its cancellation: a client that
// hangs up must not abort a write that is half done.
func (c *Ctx) Context() context.Context { return context.WithoutCancel(c.r.Context()) }

// ── Request ──────────────────────────────────────────────────────────────

// Params is the route parameter name ("*" for a wildcard).
func (c *Ctx) Params(name string, def ...string) string {
	if v, ok := c.params[name]; ok {
		return v
	}
	return first(def)
}

func first(s []string) string {
	if len(s) > 0 {
		return s[0]
	}
	return ""
}

func (c *Ctx) queryValues() url.Values {
	if c.query == nil {
		c.query = c.r.URL.Query()
	}
	return c.query
}

// Query is a query-string parameter.
func (c *Ctx) Query(key string, def ...string) string {
	if v := c.queryValues().Get(key); v != "" {
		return v
	}
	return first(def)
}

// QueryInt is a query-string parameter as an int.
func (c *Ctx) QueryInt(key string, def ...int) int {
	if n, err := strconv.Atoi(c.queryValues().Get(key)); err == nil {
		return n
	}
	if len(def) > 0 {
		return def[0]
	}
	return 0
}

// QueryBool is a query-string parameter as a bool.
func (c *Ctx) QueryBool(key string, def ...bool) bool {
	if b, err := strconv.ParseBool(c.queryValues().Get(key)); err == nil {
		return b
	}
	return len(def) > 0 && def[0]
}

// body reads the request body once.
func (c *Ctx) body_() ([]byte, error) {
	if !c.bodyRead {
		c.bodyRead = true
		c.rawBody, c.bodyErr = io.ReadAll(c.r.Body)
	}
	return c.rawBody, c.bodyErr
}

func (c *Ctx) contentType() string {
	ct, _, _ := mime.ParseMediaType(c.r.Header.Get("Content-Type"))
	return ct
}

// postValues are the fields of a form-encoded or multipart body.
func (c *Ctx) postValues() url.Values {
	if c.post != nil {
		return c.post
	}
	c.post = url.Values{}
	switch c.contentType() {
	case "application/x-www-form-urlencoded":
		if b, err := c.body_(); err == nil {
			if v, err := url.ParseQuery(string(b)); err == nil {
				c.post = v
			}
		}
	case "multipart/form-data":
		if f := c.multipart(); f != nil {
			for k, v := range f.Value {
				c.post[k] = v
			}
		}
	}
	return c.post
}

func (c *Ctx) multipart() *multipart.Form {
	if c.multi != nil {
		return c.multi
	}
	b, err := c.body_()
	if err != nil {
		return nil
	}
	r := c.r.Clone(c.r.Context())
	r.Body = io.NopCloser(bytes.NewReader(b))
	if err := r.ParseMultipartForm(int64(c.app.cfg.BodyLimit)); err != nil {
		return nil
	}
	c.multi = r.MultipartForm
	return c.multi
}

// FormValue is a form field, looked for in the query string first, then the body.
func (c *Ctx) FormValue(key string, def ...string) string {
	if v := c.queryValues().Get(key); v != "" {
		return v
	}
	if v := c.postValues().Get(key); v != "" {
		return v
	}
	return first(def)
}

// FormFile is an uploaded file.
func (c *Ctx) FormFile(key string) (*multipart.FileHeader, error) {
	f := c.multipart()
	if f == nil || len(f.File[key]) == 0 {
		return nil, http.ErrMissingFile
	}
	return f.File[key][0], nil
}

// Get is a request header.
func (c *Ctx) Get(key string, def ...string) string {
	if v := c.r.Header.Get(key); v != "" {
		return v
	}
	return first(def)
}

// Cookies is a request cookie.
func (c *Ctx) Cookies(name string, def ...string) string {
	if ck, err := c.r.Cookie(name); err == nil {
		return ck.Value
	}
	return first(def)
}

// Method is the request method.
func (c *Ctx) Method() string { return c.r.Method }

// Path is the request path.
func (c *Ctx) Path() string { return c.r.URL.Path }

var trustProxy atomic.Bool

// SetTrustProxy says whether the app runs behind a proxy that appends the
// real client address to X-Forwarded-For. Only then does IP read that header;
// otherwise the header is attacker-controlled and ignored.
func SetTrustProxy(on bool) { trustProxy.Store(on) }

// IP is the address of the client. With SetTrustProxy on it is the rightmost
// X-Forwarded-For entry (the one the trusted proxy appended, which a client
// cannot forge); otherwise, or when the header is absent, the peer address.
func (c *Ctx) IP() string {
	if trustProxy.Load() {
		if xff := c.r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if last := strings.TrimSpace(parts[len(parts)-1]); last != "" {
				return strings.Clone(last)
			}
		}
	}
	host, _, err := net.SplitHostPort(c.r.RemoteAddr)
	if err != nil {
		return c.r.RemoteAddr
	}
	return host
}

// lastForwarded is the rightmost entry of a comma-separated forwarded header,
// the one the trusted proxy appended and a client cannot forge. Empty when the
// proxy is not trusted: then the header is attacker-controlled and ignored.
func (c *Ctx) lastForwarded(name string) string {
	if !trustProxy.Load() {
		return ""
	}
	v := c.r.Header.Get(name)
	return strings.TrimSpace(v[strings.LastIndex(v, ",")+1:])
}

// Protocol is "https" for a TLS request or one a trusted proxy says was.
func (c *Ctx) Protocol() string {
	if c.r.TLS != nil {
		return "https"
	}
	if v := c.lastForwarded("X-Forwarded-Proto"); v != "" {
		return v
	}
	if strings.EqualFold(c.lastForwarded("X-Forwarded-Ssl"), "on") {
		return "https"
	}
	if v := c.lastForwarded("X-Url-Scheme"); v != "" {
		return v
	}
	return "http"
}

// Hostname is the host the client asked for.
func (c *Ctx) Hostname() string {
	if v := c.lastForwarded("X-Forwarded-Host"); v != "" {
		return v
	}
	return c.r.Host
}

// BaseURL is the scheme and host of the request.
func (c *Ctx) BaseURL() string { return c.Protocol() + "://" + c.Hostname() }

// IsWebSocketUpgrade reports whether the request asks for a WebSocket.
func (c *Ctx) IsWebSocketUpgrade() bool {
	return strings.EqualFold(c.r.Header.Get("Upgrade"), "websocket") &&
		strings.Contains(strings.ToLower(c.r.Header.Get("Connection")), "upgrade")
}

// Raw gives a WebSocket route the underlying connection and ends buffering.
func (c *Ctx) Raw() (http.ResponseWriter, *http.Request) {
	c.hijacked = true
	return c.w, c.r
}

// Request, PostArgs and URI give the few raw request details the handlers read.
func (c *Ctx) Request() *RequestView { return &RequestView{c} }

// RequestView is Ctx.Request.
type RequestView struct{ c *Ctx }

// Host is the Host header.
func (r *RequestView) Host() []byte { return []byte(r.c.r.Host) }

// PostArgs are the fields of a form-encoded body.
func (r *RequestView) PostArgs() *Args { return &Args{r.c.postValues()} }

// URI is the request URI.
func (r *RequestView) URI() *URIView { return &URIView{r.c} }

// URIView is RequestView.URI.
type URIView struct{ c *Ctx }

// QueryString is the raw query string.
func (u *URIView) QueryString() []byte { return []byte(u.c.r.URL.RawQuery) }

// QueryArgs are the query-string parameters.
func (u *URIView) QueryArgs() *Args { return &Args{u.c.queryValues()} }

// Args are named values, read as bytes.
type Args struct{ v url.Values }

// Peek is the first value of key.
func (a *Args) Peek(key string) []byte { return []byte(a.v.Get(key)) }

// All ranges over every name and value, in no particular order.
func (a *Args) All() iter.Seq2[[]byte, []byte] {
	return func(yield func([]byte, []byte) bool) {
		for k, vs := range a.v {
			for _, v := range vs {
				if !yield([]byte(k), []byte(v)) {
					return
				}
			}
		}
	}
}

// PeekMulti are all the values of key.
func (a *Args) PeekMulti(key string) [][]byte {
	out := make([][]byte, 0, len(a.v[key]))
	for _, s := range a.v[key] {
		out = append(out, []byte(s))
	}
	return out
}

// Locals stores a request-scoped value, or reads it when called with the key only.
func (c *Ctx) Locals(key any, value ...any) any {
	if len(value) == 0 {
		return c.locals[key]
	}
	if c.locals == nil {
		c.locals = map[any]any{}
	}
	c.locals[key] = value[0]
	return value[0]
}

// ── Response ─────────────────────────────────────────────────────────────

// StatusCode is the status the response will go out with: 200 until one is set.
func (c *Ctx) StatusCode() int {
	if c.status == 0 {
		return http.StatusOK
	}
	return c.status
}

// Status sets the response status.
func (c *Ctx) Status(code int) *Ctx { c.status = code; return c }

// Set sets a response header.
func (c *Ctx) Set(key, value string) { c.header.Set(key, value) }

// Append adds a value to a response header.
func (c *Ctx) Append(key string, values ...string) {
	for _, v := range values {
		c.header.Add(key, v)
	}
}

// Cookie is a response cookie.
type Cookie struct {
	Name, Value, Path, Domain string
	MaxAge                    int
	Expires                   time.Time
	Secure, HTTPOnly          bool
	SameSite                  string // "Lax", "Strict" or "None"
}

// Cookie adds a Set-Cookie header.
func (c *Ctx) Cookie(ck *Cookie) {
	out := &http.Cookie{Name: ck.Name, Value: ck.Value, Path: ck.Path, Domain: ck.Domain, MaxAge: ck.MaxAge, Expires: ck.Expires, Secure: ck.Secure, HttpOnly: ck.HTTPOnly}
	if out.Path == "" {
		out.Path = "/"
	}
	switch strings.ToLower(ck.SameSite) {
	case "strict":
		out.SameSite = http.SameSiteStrictMode
	case "none":
		out.SameSite = http.SameSiteNoneMode
	case "lax":
		out.SameSite = http.SameSiteLaxMode
	}
	c.header.Add("Set-Cookie", out.String())
}

// Send sets the response body.
func (c *Ctx) Send(b []byte) error {
	c.body.Reset()
	c.body.Write(b)
	return nil
}

// SendString sets the response body.
func (c *Ctx) SendString(s string) error {
	c.body.Reset()
	c.body.WriteString(s)
	return nil
}

// SendStatus sets the status, and the body to its text when there is none.
func (c *Ctx) SendStatus(code int) error {
	c.status = code
	if c.body.Len() == 0 {
		return c.SendString(http.StatusText(code))
	}
	return nil
}

// JSON answers with v as JSON.
func (c *Ctx) JSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.Set("Content-Type", "application/json")
	return c.Send(b)
}

var types = map[string]string{
	"html": "text/html; charset=utf-8", "json": "application/json", "txt": "text/plain; charset=utf-8",
	"css": "text/css; charset=utf-8", "js": "text/javascript; charset=utf-8", "png": "image/png",
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp",
	"pdf": "application/pdf", "csv": "text/csv; charset=utf-8",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
}

// Type sets the Content-Type from a file extension such as "html".
func (c *Ctx) Type(ext string) *Ctx {
	ext = strings.TrimPrefix(ext, ".")
	if t, ok := types[ext]; ok {
		c.Set("Content-Type", t)
	} else if t := mime.TypeByExtension("." + ext); t != "" {
		c.Set("Content-Type", t)
	}
	return c
}

// Redirect answers with a redirect, 302 unless a status is given.
func (c *Ctx) Redirect(location string, status ...int) error {
	code := http.StatusFound
	if len(status) > 0 {
		code = status[0]
	}
	c.Set("Location", location)
	c.status = code
	return nil
}

// Render renders a template into the response. With PassLocalsToViews the
// request's string-keyed Locals are added to a map bind (a key in bind wins).
// layouts, if any, wrap the view, which the layout places with {{embed}}.
func (c *Ctx) Render(name string, bind any, layouts ...string) error {
	b, err := c.RenderBytes(name, bind, layouts...)
	if err != nil {
		return err
	}
	c.Set("Content-Type", "text/html; charset=utf-8")
	return c.Send(b)
}

// RenderBytes is Render without answering with the result.
func (c *Ctx) RenderBytes(name string, bind any, layouts ...string) ([]byte, error) {
	if c.app.cfg.Views == nil {
		return nil, NewError(http.StatusInternalServerError, "no template engine configured")
	}
	if m, ok := bind.(map[string]any); ok || bind == nil {
		merged := make(map[string]any, len(m)+len(c.locals))
		if c.app.cfg.PassLocalsToViews {
			for k, v := range c.locals {
				if s, ok := k.(string); ok {
					merged[s] = v
				}
			}
		}
		for k, v := range m {
			merged[k] = v
		}
		bind = merged
	}
	var buf bytes.Buffer
	if err := c.app.cfg.Views.Render(&buf, name, bind, layouts...); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SafeRedirectPath turns a user-supplied redirect target into a same-site path,
// or "/" when it is anything else (other host, scheme, "//host", "/\\host",
// control characters). An absolute URL is accepted only for the given host
// (e.g. a Referer) and reduced to its path and query.
func SafeRedirectPath(raw, host string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "/"
	}
	if u.Host != "" {
		if host == "" || u.Host != host || (u.Scheme != "http" && u.Scheme != "https") {
			return "/"
		}
		raw = u.RequestURI()
	} else if u.Scheme != "" {
		return "/"
	}
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.ContainsAny(raw, "\\") {
		return "/"
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return "/"
		}
	}
	return raw
}
