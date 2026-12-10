package tournaments

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
)

type Tournament interface {
	EventName() string
}

type EventHandler func(ctx context.Context, tournament Tournament) error

type Dispatcher interface {
	Subscribe(eventName string, handler EventHandler)
	Dispatch(ctx context.Context, tournament Tournament) error
	DispatchAsync(ctx context.Context, tournament Tournament)
}

type InMemoryDispatcher struct {
	mu       sync.RWMutex
	handlers map[string][]EventHandler
	wg       sync.WaitGroup // in-flight DispatchAsync goroutines
}

func NewInMemoryDispatcher() *InMemoryDispatcher {
	return &InMemoryDispatcher{
		handlers: make(map[string][]EventHandler),
	}
}

func (d *InMemoryDispatcher) Subscribe(eventName string, handler EventHandler) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.handlers[eventName] = append(d.handlers[eventName], handler)
}

func (d *InMemoryDispatcher) Dispatch(ctx context.Context, tournament Tournament) error {
	d.mu.RLock()
	handlers := d.handlers[tournament.EventName()]
	d.mu.RUnlock()

	for _, handler := range handlers {
		if err := handler(ctx, tournament); err != nil {
			return err
		}
	}
	return nil
}

// DispatchAsync runs the handlers in the background. The context keeps its
// values but not its cancellation, so the work survives the request that
// started it. Panics and errors are logged, never propagated.
func (d *InMemoryDispatcher) DispatchAsync(ctx context.Context, tournament Tournament) {
	bgCtx := context.WithoutCancel(ctx)
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		defer func() {
			if r := recover(); r != nil {
				slog.Error("async domain event handler panicked", "event", tournament.EventName(), "panic", fmt.Sprint(r))
			}
		}()
		if err := d.Dispatch(bgCtx, tournament); err != nil {
			slog.Error("async domain event handler failed", "event", tournament.EventName(), "err", err)
		}
	}()
}

// Wait blocks until every in-flight DispatchAsync has finished, or ctx ends
// first (then it returns ctx's error). Call it during shutdown.
func (d *InMemoryDispatcher) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() { d.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
