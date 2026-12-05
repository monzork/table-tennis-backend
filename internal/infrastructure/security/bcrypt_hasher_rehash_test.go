package security_test

import (
	"testing"

	"table-tennis-backend/internal/infrastructure/security"

	"golang.org/x/crypto/bcrypt"
)

func TestBcryptHasher_NeedsRehash(t *testing.T) {
	hasher := security.NewBcryptHasher()

	weak, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !hasher.NeedsRehash(string(weak)) {
		t.Error("expected a minimum-cost hash to need rehashing")
	}

	current, err := hasher.Hash("secret")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if hasher.NeedsRehash(current) {
		t.Error("expected a freshly produced hash not to need rehashing")
	}

	if hasher.NeedsRehash("not-a-bcrypt-hash") {
		t.Error("expected an unreadable hash not to be rehashed")
	}
}
