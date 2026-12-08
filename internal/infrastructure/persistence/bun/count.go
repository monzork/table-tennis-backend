package bun

import (
	"context"

	"github.com/uptrace/bun"
)

// countRows is q.Count as an int, which bun returns as int64.
func countRows(ctx context.Context, q *bun.SelectQuery) (int, error) {
	n, err := q.Count(ctx)
	return int(n), err
}
