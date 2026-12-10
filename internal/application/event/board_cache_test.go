package event

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

func TestBoardCacheSharesOneBuild(t *testing.T) {
	c := NewBoardCache[int]()
	var builds atomic.Int32
	release := make(chan struct{})
	build := func() (int, error) { builds.Add(1); <-release; return 7, nil }

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, err := c.Get("e1", build); err != nil || v != 7 {
				t.Errorf("got %d, %v", v, err)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond) // let the others queue behind the first build
	close(release)
	wg.Wait()
	if n := builds.Load(); n != 1 {
		t.Fatalf("simultaneous requests share one build, got %d", n)
	}
	if _, _ = c.Get("e1", build); builds.Load() != 1 {
		t.Fatal("a fresh board is served from the cache")
	}
}

func TestBoardCacheInvalidateAndTTL(t *testing.T) {
	c := NewBoardCache[int]()
	now := time.Now()
	c.now = func() time.Time { return now }
	builds := 0
	build := func() (int, error) { builds++; return builds, nil }

	c.Get("e1", build)
	c.Invalidate("e1")
	if v, _ := c.Get("e1", build); v != 2 {
		t.Fatalf("an invalidated board is rebuilt, got build %d", v)
	}
	now = now.Add(BoardCacheTTL + time.Millisecond)
	if v, _ := c.Get("e1", build); v != 3 {
		t.Fatalf("an expired board is rebuilt, got build %d", v)
	}
	if _, err := c.Get("bad", func() (int, error) { return 0, errors.New("db") }); err == nil {
		t.Fatal("build errors are returned")
	}
	if v, err := c.Get("bad", func() (int, error) { return 9, nil }); err != nil || v != 9 {
		t.Fatal("errors are not cached")
	}
}

// A build that began before an invalidation holds the old data: later requests
// must not share it, and it must not be stored.
func TestBoardCacheBuildRacingInvalidate(t *testing.T) {
	c := NewBoardCache[string]()
	started, release := make(chan struct{}), make(chan struct{})
	old := make(chan string)
	go func() {
		v, _ := c.Get("e1", func() (string, error) { close(started); <-release; return "old", nil })
		old <- v
	}()
	<-started
	c.Invalidate("e1") // a write lands while the old build is still reading

	if v, _ := c.Get("e1", func() (string, error) { return "new", nil }); v != "new" {
		t.Fatalf("a request after the write must not join the old build, got %q", v)
	}
	close(release)
	if v := <-old; v != "old" {
		t.Fatalf("the requester that started it still gets its result, got %q", v)
	}
	if v, _ := c.Get("e1", func() (string, error) { return "newer", nil }); v != "new" {
		t.Fatalf("the old build must not overwrite the newer entry, got %q", v)
	}
}

func TestInvalidateBoardsMapsRooms(t *testing.T) {
	c := NewBoardCache[int]()
	builds := 0
	build := func() (int, error) { builds++; return builds, nil }
	c.Get("t1", build)
	InvalidateBoards("tournament_t1")
	if v, _ := c.Get("t1", build); v != 2 {
		t.Fatalf("a tournament room invalidates that tournament's board, got build %d", v)
	}
	InvalidateBoards("t1")
	if v, _ := c.Get("t1", build); v != 3 {
		t.Fatalf("an event room invalidates that event's board, got build %d", v)
	}
}

// A board rendered several ways is stored as "id|variant"; dropping the id
// drops every variant, and no other board.
func TestBoardCacheInvalidateDropsVariants(t *testing.T) {
	c := NewBoardCache[int]()
	builds := 0
	build := func() (int, error) { builds++; return builds, nil }
	for _, k := range []string{"e1|en|columns", "e1|es|tables", "e10|en|columns"} {
		c.Get(k, build)
	}
	c.Invalidate("e1")
	before := builds
	c.Get("e1|en|columns", build)
	c.Get("e1|es|tables", build)
	if builds != before+2 {
		t.Fatalf("both variants of e1 are rebuilt, got %d builds", builds-before)
	}
	c.Get("e10|en|columns", build)
	if builds != before+2 {
		t.Fatal("e10 only shares a prefix of the id and must stay cached")
	}
}

// A key that aliases a reused buffer (c.Params in Fiber) must not corrupt the maps.
func TestBoardCacheKeepsItsOwnCopyOfKeys(t *testing.T) {
	c := NewBoardCache[int]()
	buf := []byte("board-1")
	builds := 0
	build := func() (int, error) { builds++; return builds, nil }
	c.Get(unsafeString(buf), build)
	copy(buf, "xxxxxxx") // the request buffer is reused
	c.Invalidate("board-1")
	c.Get("board-1", build)
	if builds != 2 {
		t.Fatalf("invalidating the original key must reach the cached board, got %d builds", builds)
	}
}

func TestBoardCacheBoundsStoredVariants(t *testing.T) {
	c := NewBoardCache[int]()
	now := time.Now()
	c.now = func() time.Time { return now }
	for i := 0; i < maxBoardEntries; i++ {
		c.Get("e|"+string(rune('a'+i%26))+time.Duration(i).String(), func() (int, error) { return i, nil })
	}
	now = now.Add(2 * BoardCacheTTL) // all of them are now expired
	c.Get("e|one-more", func() (int, error) { return 1, nil })
	if len(c.entries) != 1 {
		t.Fatalf("expired variants are swept when the store is full, %d left", len(c.entries))
	}
}

func unsafeString(b []byte) string { return unsafe.String(&b[0], len(b)) }

func TestBoardCacheTTLUsesItsOwnLifetime(t *testing.T) {
	c := NewBoardCacheTTL[int](time.Hour)
	now := time.Now()
	c.now = func() time.Time { return now }
	calls := 0
	build := func() (int, error) { calls++; return calls, nil }
	c.Get("k", build)
	now = now.Add(10 * time.Minute) // far past the board TTL, inside this one
	if v, _ := c.Get("k", build); v != 1 || calls != 1 {
		t.Fatalf("still fresh: v=%d calls=%d", v, calls)
	}
	now = now.Add(2 * time.Hour)
	if v, _ := c.Get("k", build); v != 2 {
		t.Fatalf("expired: v=%d", v)
	}
}
