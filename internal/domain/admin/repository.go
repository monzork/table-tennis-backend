package admin

import "context"

// Repository stores the administrators who may sign in.
type Repository interface {
	GetByUsername(ctx context.Context, username string) (*Admin, error)
	Save(ctx context.Context, a *Admin) error
}
