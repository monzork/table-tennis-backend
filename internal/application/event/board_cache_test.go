package event

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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
