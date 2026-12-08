package bun_test

import (
	"context"
	"testing"
)

// A lasting database error used to make PIN generation spin forever.
func TestMatchRepository_GenerateUniquePin_ReturnsOnDeadDatabase(t *testing.T) {
	f := newMatchTestFixture(t)
	if err := f.matchRepo.DB().Close(); err != nil {
		t.Fatal(err)
	}
	if pin := f.matchRepo.GenerateUniquePin(context.Background()); len(pin) != 4 {
		t.Errorf("got %q", pin)
	}
}
