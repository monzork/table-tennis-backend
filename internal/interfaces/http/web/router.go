package web

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// route is one entry of the stack: a route, or middleware when prefix is set.
type route struct {
	method   string // "" matches every method
	segs     []string
	prefix   bool // matches the path and everything below it
	handlers []Handler
}

// splitPath normalises a path to its segments: no empty ones, so a trailing
// slash does not matter.
func splitPath(p string) []string {
	var segs []string
	for _, s := range strings.Split(p, "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	return segs
}

// match reports whether the route handles c, and whether only its method kept
// it from doing so. Literals compare without case; ":name" takes a segment and
// "*" the rest of the path.
func (rt *route) match(c *Ctx) (ok, pathOnly bool) {
	segs := c.pathSegs
	if !rt.matchPath(segs, c) {
		return false, false
	}
	if rt.method != "" && rt.method != c.r.Method && !(rt.method == http.MethodGet && c.r.Method == http.MethodHead) {
		return false, true
	}
	return true, false
}

func (rt *route) matchPath(segs []string, c *Ctx) bool {
	params := map[string]string(nil)
	for i, want := range rt.segs {
		if want == "*" {
			if params == nil {
				params = map[string]string{}
			}
			params["*"] = strings.Join(segs[min(i, len(segs)):], "/")
			c.params = params
			return true
		}
		if i >= len(segs) {
			return false
		}
		if strings.HasPrefix(want, ":") {
			if params == nil {
				params = map[string]string{}
			}
			v, err := url.PathUnescape(segs[i])
			if err != nil {
				v = segs[i]
			}
			params[want[1:]] = v
			continue
		}
		if !strings.EqualFold(want, segs[i]) {
			return false
		}
	}
	if !rt.prefix && len(segs) != len(rt.segs) {
		return false
	}
	c.params = params
	return true
}

func (a *App) add(method, p string, prefix bool, handlers []Handler) {
	if len(handlers) == 0 {
		return
	}
	a.stack = append(a.stack, &route{method: method, segs: splitPath(p), prefix: prefix, handlers: handlers})
}

// Use adds middleware for every path, or for those under a prefix when the
// first argument is one.
func (a *App) Use(args ...any) { a.use("", args) }

func (a *App) use(base string, args []any) {
	p := base
	var handlers []Handler
	for i, arg := range args {
		switch v := arg.(type) {
		case string:
			if i == 0 {
				p = joinPath(base, v)
			}
		case Handler:
			handlers = append(handlers, v)
		case func(*Ctx) error:
			handlers = append(handlers, v)
		}
	}
	a.add("", p, true, handlers)
}

// All adds a route for every method.
func (a *App) All(p string, h ...Handler) { a.add("", p, false, h) }

// Get, Post, Put, Delete, Patch, Head and Options add a route. A GET route
// answers HEAD too.
func (a *App) Get(p string, h ...Handler)     { a.add(http.MethodGet, p, false, h) }
func (a *App) Post(p string, h ...Handler)    { a.add(http.MethodPost, p, false, h) }
func (a *App) Put(p string, h ...Handler)     { a.add(http.MethodPut, p, false, h) }
func (a *App) Delete(p string, h ...Handler)  { a.add(http.MethodDelete, p, false, h) }
func (a *App) Patch(p string, h ...Handler)   { a.add(http.MethodPatch, p, false, h) }
func (a *App) Options(p string, h ...Handler) { a.add(http.MethodOptions, p, false, h) }

// Group returns a router whose paths start with prefix; handlers given here
// run before every route added through it.
func (a *App) Group(prefix string, h ...Handler) *Group {
	g := &Group{app: a, prefix: prefix}
	if len(h) > 0 {
		a.add("", prefix, true, h)
	}
	return g
}

// Group is a prefix of an App.
type Group struct {
	app    *App
	prefix string
}

// Use adds middleware for the group's paths.
func (g *Group) Use(h ...Handler) { g.app.add("", g.prefix, true, h) }

func (g *Group) Get(p string, h ...Handler)    { g.app.Get(joinPath(g.prefix, p), h...) }
func (g *Group) Post(p string, h ...Handler)   { g.app.Post(joinPath(g.prefix, p), h...) }
func (g *Group) Put(p string, h ...Handler)    { g.app.Put(joinPath(g.prefix, p), h...) }
func (g *Group) Delete(p string, h ...Handler) { g.app.Delete(joinPath(g.prefix, p), h...) }
func (g *Group) Patch(p string, h ...Handler)  { g.app.Patch(joinPath(g.prefix, p), h...) }

func joinPath(prefix, p string) string { return path.Join("/", prefix, p) }

// Static configures App.Static.
type Static struct {
	// MaxAge is the Cache-Control max-age in seconds; 0 sends none.
	MaxAge int
	// CacheDuration is how long a file is served from memory before the disk is
	// looked at again to see whether it changed. Default 10 minutes.
	CacheDuration time.Duration
}

// maxCachedFile is the largest file kept in memory; bigger ones stream from disk.
const maxCachedFile = 1 << 20

type cachedFile struct {
	name    string
	data    []byte
	mod     time.Time
	ctype   string
	lastMod string
	checked time.Time
}

func newCachedFile(name string, data []byte, mod time.Time) *cachedFile {
	ctype := mime.TypeByExtension(filepath.Ext(name))
	if ctype == "" {
		ctype = http.DetectContentType(data)
	}
	return &cachedFile{name: name, data: data, mod: mod, ctype: ctype, lastMod: mod.UTC().Format(http.TimeFormat)}
}

// serve answers from memory. A plain GET is written straight from the cached
// bytes; ranges and conditional requests go through http.ServeContent.
func (f *cachedFile) serve(c *Ctx) {
	h := c.r.Header
	if h.Get("Range") != "" || h.Get("If-Range") != "" || h.Get("If-Modified-Since") != "" || h.Get("If-None-Match") != "" {
		http.ServeContent(c, c.r, f.name, f.mod, bytes.NewReader(f.data))
		return
	}
	c.Set("Content-Type", f.ctype)
	c.Set("Last-Modified", f.lastMod)
	c.body.Grow(len(f.data))
	c.body.Write(f.data)
}

// Static serves the directory (or single file) root under prefix. A path with
// no such file carries on to the next route; directories are never listed.
// Files up to 1 MiB are kept in memory, so a request costs no disk access.
func (a *App) Static(prefix, root string, opts ...Static) {
	var opt Static
	if len(opts) > 0 {
		opt = opts[0]
	}
	if opt.CacheDuration <= 0 {
		opt.CacheDuration = 10 * time.Minute
	}
	segs := splitPath(prefix)
	var mu sync.RWMutex
	cache := map[string]*cachedFile{} // bounded by the files under root
	a.add("", prefix, true, []Handler{func(c *Ctx) error {
		if c.r.Method != http.MethodGet && c.r.Method != http.MethodHead {
			return c.Next()
		}
		if opt.MaxAge > 0 {
			cc := "public, max-age=" + strconv.Itoa(opt.MaxAge)
			// A ?v= URL changes when the file does, and fonts are named by hash:
			// neither is ever stale, so the browser need not ask again.
			if c.r.URL.Query().Get("v") != "" || strings.HasSuffix(c.r.URL.Path, ".woff2") {
				cc = "public, max-age=31536000, immutable"
			}
			c.Set("Cache-Control", cc)
		}
		key, now := c.r.URL.Path, time.Now()
		mu.RLock()
		hit := cache[key]
		mu.RUnlock()
		if hit != nil && now.Sub(hit.checked) < opt.CacheDuration {
			hit.serve(c)
			return nil
		}
		file := root
		if info, err := os.Stat(root); err == nil && info.IsDir() {
			rel := path.Clean("/" + strings.Join(c.pathSegs[len(segs):], "/"))
			file = filepath.Join(root, filepath.FromSlash(rel))
			if info, err := os.Stat(file); err == nil && info.IsDir() {
				file = filepath.Join(file, "index.html")
			}
		} else if len(c.pathSegs) != len(segs) {
			return c.Next()
		}
		f, err := os.Open(file)
		if err != nil {
			return c.Next()
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || info.IsDir() {
			return c.Next()
		}
		if info.Size() > maxCachedFile {
			http.ServeContent(c, c.r, info.Name(), info.ModTime(), f)
			return nil
		}
		if hit == nil || !hit.mod.Equal(info.ModTime()) {
			data, err := io.ReadAll(f)
			if err != nil {
				return c.Next()
			}
			hit = newCachedFile(file, data, info.ModTime())
		}
		fresh := *hit
		fresh.checked = now
		mu.Lock()
		cache[key] = &fresh
		mu.Unlock()
		fresh.serve(c)
		return nil
	}})
}
