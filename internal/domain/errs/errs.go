// Package errs marks errors whose cause is the request rather than the server,
// so the HTTP layer can pick a status without reading the message.
package errs

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalid marks a rule violation whose message is safe to show.
	ErrInvalid = errors.New("invalid request")
	// ErrNotFound marks something that does not exist.
	ErrNotFound = errors.New("not found")
)

type marked struct {
	error
	kind error
}

func (m *marked) Is(target error) bool { return target == m.kind }
func (m *marked) Unwrap() error        { return m.error }

// Invalid is fmt.Errorf for errors matching ErrInvalid.
func Invalid(format string, args ...any) error {
	return &marked{fmt.Errorf(format, args...), ErrInvalid}
}

// NotFound is fmt.Errorf for errors matching ErrNotFound.
func NotFound(format string, args ...any) error {
	return &marked{fmt.Errorf(format, args...), ErrNotFound}
}
