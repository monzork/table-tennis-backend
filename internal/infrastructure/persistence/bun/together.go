package bun

import (
	"context"

	"github.com/uptrace/bun"
	"golang.org/x/sync/errgroup"
)

type readFunc func(context.Context) error

// together runs independent reads at once, so their round trips overlap. Inside
// a transaction they share one connection, so there they run in turn.
func together(ctx context.Context, reads ...readFunc) error {
	if _, inTx := ctx.Value(txKey{}).(bun.Tx); inTx {
		for _, read := range reads {
			if err := read(ctx); err != nil {
				return err
			}
		}
		return nil
	}
	group, groupCtx := errgroup.WithContext(ctx)
	for _, read := range reads {
		group.Go(func() error { return read(groupCtx) })
	}
	return group.Wait()
}
