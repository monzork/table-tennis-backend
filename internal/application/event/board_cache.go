package event

import (
	"strings"
	"sync"
	"time"
)

// BoardCacheTTL caps how long a built board is shared. Writes that broadcast
// invalidate it at once; the cap only covers writes that never broadcast.
const BoardCacheTTL = 3 * time.Second

// BoardCache lets simultaneous screens share one build of a board. A build is
// dropped by Invalidate, and one that started before an Invalidate is never
// stored or handed to a request that came after it.
// ponytail: the per-key version map only grows, one counter per board ever
// viewed; fine for a tournament's worth of boards, prune if it ever matters.
type BoardCache[T any] struct {
	mu      sync.Mutex
	ttl     time.Duration
	now     func() time.Time
	version map[string]uint64
	entries map[string]boardEntry[T]
	flights map[string]*boardFlight[T]
}

type boardEntry[T any] struct {
	version uint64
	at      time.Time
	val     T
}

type boardFlight[T any] struct {
	version uint64
	done    chan struct{}
	val     T
	err     error
}

// NewBoardCache returns a cache registered for InvalidateBoards.
func NewBoardCache[T any]() *BoardCache[T] { return NewBoardCacheTTL[T](BoardCacheTTL) }

// NewBoardCacheTTL is NewBoardCache with its own freshness cap, for data that
// changes less often than a live board.
func NewBoardCacheTTL[T any](ttl time.Duration) *BoardCache[T] {
	c := &BoardCache[T]{
		ttl: ttl, now: time.Now,
		version: map[string]uint64{}, entries: map[string]boardEntry[T]{}, flights: map[string]*boardFlight[T]{},
	}
	registerBoardCache(c)
	return c
}

// Get returns the board under key, building it with build when none is fresh.
// Concurrent misses share one build. Errors are not cached.
func (c *BoardCache[T]) Get(key string, build func() (T, error)) (T, error) {
	c.mu.Lock()
	v := c.version[key]
	if e, ok := c.entries[key]; ok && e.version == v && c.now().Sub(e.at) < c.ttl {
		c.mu.Unlock()
		return e.val, nil
	}
	if f, ok := c.flights[key]; ok && f.version == v {
		c.mu.Unlock()
		<-f.done
		return f.val, f.err
	}
	f := &boardFlight[T]{version: v, done: make(chan struct{})}
	// Keys often come from c.Params, which aliases a request buffer Fiber reuses:
	// a key kept in a map must be its own copy.
	key = strings.Clone(key)
	c.flights[key] = f
	c.version[key] = v
	c.mu.Unlock()

	f.val, f.err = build()

	c.mu.Lock()
	if c.flights[key] == f {
		delete(c.flights, key)
	}
	if f.err == nil && c.version[key] == f.version {
		if len(c.entries) >= maxBoardEntries {
			for k, e := range c.entries { // expired entries are dead weight
				if c.now().Sub(e.at) >= c.ttl {
					delete(c.entries, k)
				}
			}
		}
		c.entries[key] = boardEntry[T]{version: f.version, at: c.now(), val: f.val}
	}
	c.mu.Unlock()
	close(f.done)
	return f.val, f.err
}

// maxBoardEntries bounds the stored boards when keys carry variants (filters, language).
const maxBoardEntries = 512

// Invalidate drops the board under key, and every variant stored as "key|...";
// a build in flight is not reused after it.
func (c *BoardCache[T]) Invalidate(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.version[key]++
	delete(c.entries, key)
	prefix := key + "|"
	for k := range c.version {
		if strings.HasPrefix(k, prefix) {
			c.version[k]++
			delete(c.entries, k)
		}
	}
}

type boardInvalidator interface{ Invalidate(key string) }

var (
	boardCachesMu sync.Mutex
	boardCaches   []boardInvalidator
)

func registerBoardCache(c boardInvalidator) {
	boardCachesMu.Lock()
	defer boardCachesMu.Unlock()
	boardCaches = append(boardCaches, c)
}

// InvalidateBoards drops the cached boards a live-update room stands for: a
// room is an event's id, or "tournament_<id>" for a tournament's board. The
// hub calls it before every broadcast, ahead of the screens' reload.
func InvalidateBoards(room string) {
	id := strings.TrimPrefix(room, "tournament_")
	boardCachesMu.Lock()
	caches := append([]boardInvalidator(nil), boardCaches...)
	boardCachesMu.Unlock()
	for _, c := range caches {
		c.Invalidate(id)
	}
}
