package player

import "context"

// HoldWriter persists players' division holds.
type HoldWriter interface {
	UpdateDivisionHolds(ctx context.Context, players []*Player) error
}
