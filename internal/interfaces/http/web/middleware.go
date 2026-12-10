package web

import (
	"compress/gzip"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Helmet sets the security headers a browser should get on every response.
// Embedder policy is a parameter because "require-corp" blocks cross-origin
// assets that do not opt in.
func Helmet(embedderPolicy string) Handler {
	if embedderPolicy == "" {
		embedderPolicy = "require-corp"
	}
	return func(c *Ctx) error {
		// ponytail: no script-src yet - the pages use inline scripts and htmx hx-on
		// handlers, so a strict one would break them. Add one (with nonces) once
		// those are moved out; until then this only stops framing and <base>/<object> tricks.
		c.Set("Content-Security-Policy", "frame-ancestors 'self'; base-uri 'self'; object-src 'none'; form-action 'self'")
		c.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		// Browsers ignore this over plain HTTP, so it only takes effect behind TLS.
		c.Set("Strict-Transport-Security", "max-age=15552000; includeSubDomains")
		c.Set("X-XSS-Protection", "0")
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("X-Frame-Options", "SAMEORIGIN")
		c.Set("Cross-Origin-Embedder-Policy", embedderPolicy)
		c.Set("Cross-Origin-Opener-Policy", "same-origin")
		c.Set("Cross-Origin-Resource-Policy", "same-origin")
		c.Set("Origin-Agent-Cluster", "?1")
		c.Set("Referrer-Policy", "no-referrer")
		c.Set("X-DNS-Prefetch-Control", "off")
		c.Set("X-Download-Options", "noopen")
		c.Set("X-Permitted-Cross-Domain-Policies", "none")
		return c.Next()
	}
}

// CORSConfig configures CORS.
type CORSConfig struct {
	// AllowOrigins lists the origins that may read responses.
	AllowOrigins     []string
	AllowHeaders     string
	AllowCredentials bool
}

// CORS lets the listed origins read responses and answers their preflights.
// Other origins get the response without the permission headers.
func CORS(cfg CORSConfig) Handler {
	allowed := map[string]bool{}
	for _, o := range cfg.AllowOrigins {
		allowed[strings.TrimSpace(o)] = true
	}
	return func(c *Ctx) error {
		origin := c.Get("Origin")
		c.Append("Vary", "Origin")
		if origin == "" || !allowed[origin] {
			return c.Next()
		}
		c.Set("Access-Control-Allow-Origin", origin)
		if cfg.AllowCredentials {
			c.Set("Access-Control-Allow-Credentials", "true")
		}
		if c.Method() == http.MethodOptions && c.Get("Access-Control-Request-Method") != "" {
			c.Append("Vary", "Access-Control-Request-Method", "Access-Control-Request-Headers")
			c.Set("Access-Control-Allow-Methods", "GET,POST,HEAD,PUT,DELETE,PATCH")
			if cfg.AllowHeaders != "" {
				c.Set("Access-Control-Allow-Headers", cfg.AllowHeaders)
			} else if h := c.Get("Access-Control-Request-Headers"); h != "" {
				c.Set("Access-Control-Allow-Headers", h)
			}
			return c.SendStatus(http.StatusNoContent)
		}
		return c.Next()
	}
}

var gzipPool = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(nil, gzip.DefaultCompression)
	return w
}}

// compressible says whether a content type shrinks enough to be worth it.
func compressible(ct string) bool {
	ct = strings.ToLower(ct)
	return strings.HasPrefix(ct, "text/") || strings.Contains(ct, "json") || strings.Contains(ct, "javascript") ||
		strings.Contains(ct, "xml") || strings.Contains(ct, "svg")
}

// Compress gzips text responses for clients that accept it.
func Compress() Handler {
	return func(c *Ctx) error {
		err := c.Next()
		if err != nil {
			return err
		}
		c.Append("Vary", "Accept-Encoding")
		if c.body.Len() < 256 || c.header.Get("Content-Encoding") != "" || c.status == http.StatusNoContent || c.status == http.StatusNotModified ||
			c.status == http.StatusPartialContent || !compressible(c.header.Get("Content-Type")) ||
			!acceptsGzip(c.Get("Accept-Encoding")) {
			return nil
		}
		var out strings.Builder
		zw := gzipPool.Get().(*gzip.Writer)
		defer gzipPool.Put(zw)
		zw.Reset(&out)
		if _, err := zw.Write(c.body.Bytes()); err != nil {
			return err
		}
		if err := zw.Close(); err != nil {
			return err
		}
		c.body.Reset()
		c.body.WriteString(out.String())
		c.Set("Content-Encoding", "gzip")
		c.header.Del("Content-Length")
		c.header.Del("Etag")
		return nil
	}
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		q := 1.0
		if v, ok := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q="); ok {
			q, _ = strconv.ParseFloat(v, 64)
		}
		return q > 0
	}
	return false
}

// LimiterConfig configures Limiter.
type LimiterConfig struct {
	// Max requests per key in each Expiration window.
	Max        int
	Expiration time.Duration
	// KeyGenerator names the client; the default is its address.
	KeyGenerator func(*Ctx) string
	// LimitReached answers a request over the limit; the default is a 429.
	LimitReached func(*Ctx) error
}

type window struct {
	count int
	reset time.Time
}

// Limiter allows each client Max requests in every Expiration window. Each
// Limiter keeps its own counts, in memory.
func Limiter(cfg LimiterConfig) Handler {
	if cfg.Max <= 0 {
		cfg.Max = 5
	}
	if cfg.Expiration <= 0 {
		cfg.Expiration = time.Minute
	}
	if cfg.KeyGenerator == nil {
		cfg.KeyGenerator = func(c *Ctx) string { return c.IP() }
	}
	if cfg.LimitReached == nil {
		cfg.LimitReached = func(c *Ctx) error { return c.SendStatus(http.StatusTooManyRequests) }
	}
	var mu sync.Mutex
	windows := map[string]*window{}
	var lastSweep time.Time
	return func(c *Ctx) error {
		key, now := cfg.KeyGenerator(c), time.Now()
		mu.Lock()
		if now.Sub(lastSweep) > cfg.Expiration { // forget the windows that are over
			for k, w := range windows {
				if now.After(w.reset) {
					delete(windows, k)
				}
			}
			lastSweep = now
		}
		w := windows[key]
		if w == nil || now.After(w.reset) {
			w = &window{reset: now.Add(cfg.Expiration)}
			windows[key] = w
		}
		w.count++
		count, reset := w.count, w.reset
		mu.Unlock()

		c.Set("X-RateLimit-Limit", strconv.Itoa(cfg.Max))
		c.Set("X-RateLimit-Remaining", strconv.Itoa(max(cfg.Max-count, 0)))
		c.Set("X-RateLimit-Reset", strconv.Itoa(int(time.Until(reset).Seconds())+1))
		if count > cfg.Max {
			c.Set("Retry-After", strconv.Itoa(int(time.Until(reset).Seconds())+1))
			return cfg.LimitReached(c)
		}
		return c.Next()
	}
}

// Recover turns a panic in a handler into a logged 500, with its stack.
func Recover() Handler {
	return func(c *Ctx) (err error) {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("panic recovered", "path", c.Path(), "panic", r, "stack", string(debug.Stack()))
				err = NewError(http.StatusInternalServerError, "Internal Server Error")
			}
		}()
		return c.Next()
	}
}
