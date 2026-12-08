package account

import "context"

// Identity is who an external sign-in provider says the visitor is.
type Identity struct {
	Sub, Email, Name, Picture string
}

// IdentityProvider is an external "sign in with" service.
type IdentityProvider interface {
	AuthCodeURL(state string) string
	Exchange(ctx context.Context, code string) (*Identity, error)
}
