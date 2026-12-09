// Package web is the small HTTP toolkit of the interface layer, built on
// net/http alone. It keeps the handler shape the project grew up with -- an
// ordered stack of routes and middleware, a request context with Params, Query,
// Render and friends, and handlers that return an error -- so the handlers read
// the same while nothing here depends on a third-party framework.
package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime/debug"
	"strings"
	"time"
)

// Handler handles a request; returning an error hands it to the app's
// ErrorHandler.
type Handler func(*Ctx) error

// Map is the data a template renders.
type Map = map[string]any

// Config configures an App.
type Config struct {
	// Views renders templates; Ctx.Render needs it.
	Views *Templates
	// PassLocalsToViews makes the request's Locals available to every template.
	PassLocalsToViews bool
	// ErrorHandler answers a request whose handler returned an error. The
	// default answers with the error's status and message as plain text.
	ErrorHandler func(*Ctx, error) error
	// ReadTimeout and IdleTimeout are those of the server. WriteTimeout bounds
	// writing each response once the handler is done, however long that took.
	ReadTimeout, WriteTimeout, IdleTimeout time.Duration
	// BodyLimit caps a request body in bytes. Default 4 MiB.
	BodyLimit int
}

// App routes requests through its stack, in the order things were added: a
// route or middleware runs when its path matches, and carries on to the next
// match only when it calls Ctx.Next.
type App struct {
	cfg    Config
	stack  []*route
	server *http.Server
}

// New returns an App.
func New(config ...Config) *App {
	app := &App{}
	if len(config) > 0 {
		app.cfg = config[0]
	}
	if app.cfg.BodyLimit <= 0 {
		app.cfg.BodyLimit = 4 * 1024 * 1024
	}
	if app.cfg.ErrorHandler == nil {
		app.cfg.ErrorHandler = defaultErrorHandler
	}
	return app
}

// Views is the app's template engine, nil when none was configured.
func (a *App) Views() *Templates { return a.cfg.Views }

func defaultErrorHandler(c *Ctx, err error) error {
	code, msg := http.StatusInternalServerError, err.Error()
	var e *Error
	if errors.As(err, &e) {
		code, msg = e.Code, e.Message
	}
	return c.Status(code).SendString(msg)
}

// ServeHTTP makes App an http.Handler.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, int64(a.cfg.BodyLimit))
	c := newCtx(a, w, r)
	defer func() {
		// A panic fails its own request; Recover turns it into a logged 500 first.
		if rec := recover(); rec != nil {
			slog.Error("panic serving request", "path", r.URL.Path, "panic", rec, "stack", string(debug.Stack()))
			c.reset()
			_ = c.Status(http.StatusInternalServerError).SendString(http.StatusText(http.StatusInternalServerError))
		}
		c.flush()
	}()
	c.idx = -1
	var err error
	if r.ContentLength > int64(a.cfg.BodyLimit) {
		err = NewError(http.StatusRequestEntityTooLarge)
	} else {
		err = a.next(c)
	}
	if err != nil {
		if herr := a.cfg.ErrorHandler(c, err); herr != nil {
			c.reset()
			_ = c.Status(http.StatusInternalServerError).SendString(http.StatusText(http.StatusInternalServerError))
		}
	}
}

// next runs the next route in the stack that matches the request.
func (a *App) next(c *Ctx) error {
	for c.idx++; c.idx < len(a.stack); c.idx++ {
		rt := a.stack[c.idx]
		ok, pathOnly := rt.match(c)
		if pathOnly {
			c.pathMatched = true
		}
		if !ok {
			continue
		}
		c.route, c.hidx = rt, 0
		return rt.handlers[0](c)
	}
	if c.pathMatched {
		return NewError(http.StatusMethodNotAllowed, "Method Not Allowed")
	}
	return NewError(http.StatusNotFound, fmt.Sprintf("Cannot %s %s", c.r.Method, c.r.URL.Path))
}

// Test serves req without a network and returns the response, for tests. The
// optional timeout argument is accepted for compatibility and ignored.
func (a *App) Test(req *http.Request, _ ...int) (*http.Response, error) {
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	return rec.Result(), nil
}

// Listen serves on addr until Shutdown.
func (a *App) Listen(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return a.Listener(ln)
}

// Listener serves on ln until Shutdown.
func (a *App) Listener(ln net.Listener) error {
	a.server = &http.Server{
		Handler:           a,
		ReadTimeout:       a.cfg.ReadTimeout,
		ReadHeaderTimeout: 10 * time.Second,
		// No server-wide WriteTimeout: net/http counts it from the request's arrival, so
		// it would cut off the answer of any handler that runs longer than it. flush
		// applies it to the writing of each response instead.
		IdleTimeout: a.cfg.IdleTimeout,
	}
	if err := a.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown stops the server, waiting for requests in flight until ctx ends.
func (a *App) Shutdown(ctx context.Context) error {
	if a.server == nil {
		return nil
	}
	return a.server.Shutdown(ctx)
}

// ShutdownWithTimeout is Shutdown with a deadline.
func (a *App) ShutdownWithTimeout(d time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return a.Shutdown(ctx)
}

// Error is an error with the HTTP status to answer with.
type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string { return e.Message }

// NewError returns an Error; the message defaults to the status text.
func NewError(code int, message ...string) *Error {
	msg := http.StatusText(code)
	if len(message) > 0 {
		msg = strings.Join(message, " ")
	}
	return &Error{Code: code, Message: msg}
}

// ErrUpgradeRequired answers a WebSocket route reached without an upgrade.
var ErrUpgradeRequired = NewError(http.StatusUpgradeRequired, "Upgrade Required")
