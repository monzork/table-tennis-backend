package pin_test

import (
	"testing"

	"table-tennis-backend/internal/domain/pin"
)

func TestUniqueInBatch(t *testing.T) {
	used := map[string]bool{}
	for range 200 {
		if p := pin.UniqueInBatch(used); len(p) != 4 || p < "1000" {
			t.Fatalf("bad PIN %q", p)
		}
	}
	if len(used) != 200 {
		t.Errorf("repeated PINs: %d distinct of 200", len(used))
	}
}
