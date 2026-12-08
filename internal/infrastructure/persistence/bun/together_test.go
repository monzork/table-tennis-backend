package bun

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/uptrace/bun"
)

// Outside a transaction the reads overlap; inside one they must not, since they
// share a connection.
func TestTogether(t *testing.T) {
	var started sync.WaitGroup
	started.Add(2)
	overlap := func(context.Context) error {
		started.Done()
		started.Wait() // deadlocks unless both run at once
		return nil
	}
	if err := together(context.Background(), overlap, overlap); err != nil {
		t.Fatal(err)
	}

	inTx := context.WithValue(context.Background(), txKey{}, bun.Tx{})
	var order []int
	failed := errors.New("boom")
	err := together(inTx,
		func(context.Context) error { order = append(order, 1); return nil },
		func(context.Context) error { order = append(order, 2); return failed },
		func(context.Context) error { order = append(order, 3); return nil },
	)
	if !errors.Is(err, failed) || len(order) != 2 || order[0] != 1 {
		t.Errorf("order=%v err=%v", order, err)
	}
}
