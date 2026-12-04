package player

import "context"

// Actions recorded in the ID document access log.
const (
	IDAccessView   = "view"
	IDAccessExport = "export"
)

// IDAccess is one admin looking at, or exporting, one player's ID photos.
type IDAccess struct {
	AdminUsername string
	PlayerID      string
	Action        string
	TournamentID  string // set for exports only
}

type IDAccessLog interface {
	Record(ctx context.Context, entries []IDAccess) error
}

// PhotoRemover deletes a stored ID photo by its object path.
type PhotoRemover interface {
	Delete(ctx context.Context, path string) error
}

type actorKey struct{}

// WithActor tags ctx with the admin performing the request, for the access log.
func WithActor(ctx context.Context, adminUsername string) context.Context {
	return context.WithValue(ctx, actorKey{}, adminUsername)
}

// Actor returns the admin set by WithActor, or "unknown".
func Actor(ctx context.Context) string {
	if a, ok := ctx.Value(actorKey{}).(string); ok && a != "" {
		return a
	}
	return "unknown"
}
