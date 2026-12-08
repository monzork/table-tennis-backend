package errs

import (
	"errors"
	"io"
	"testing"
)

func TestMarkedErrors(t *testing.T) {
	sentinel := Invalid("cannot do that")
	if !errors.Is(sentinel, sentinel) || !errors.Is(sentinel, ErrInvalid) || errors.Is(sentinel, ErrNotFound) {
		t.Error("wrong classification for Invalid")
	}
	wrapped := NotFound("match not found: %w", io.EOF)
	if !errors.Is(wrapped, ErrNotFound) || !errors.Is(wrapped, io.EOF) || wrapped.Error() != "match not found: EOF" {
		t.Errorf("wrong NotFound: %v", wrapped)
	}
}
