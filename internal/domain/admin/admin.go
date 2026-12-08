package admin

import (
	"table-tennis-backend/internal/domain/errs"
)

type Admin struct {
	ID           string
	Username     string
	PasswordHash string
}

// NewAdmin creates a new admin entity with a pre-hashed password
func NewAdmin(id, username, passwordHash string) (*Admin, error) {
	if username == "" || passwordHash == "" {
		return nil, errs.Invalid("username and password hash cannot be empty")
	}

	return &Admin{
		ID:           id,
		Username:     username,
		PasswordHash: passwordHash,
	}, nil
}
