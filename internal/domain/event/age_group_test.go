package event

import (
	"testing"
	"time"

	"table-tennis-backend/internal/domain/player"
)

func TestOwnAgeCategoryBoundaries(t *testing.T) {
	for age, want := range map[int]string{16: "u17", 17: "17-25", 25: "17-25", 26: "26-30", 30: "26-30", 31: "31-40", 40: "31-40", 41: "41+", 70: "41+"} {
		p := &player.Player{Birthdate: time.Date(2026-age, 1, 1, 0, 0, 0, 0, time.UTC)}
		if got := OwnAgeCategory(p, 2026); got != want {
			t.Errorf("age %d: got %q, want %q", age, got, want)
		}
		if age > 16 && IsAgeEligible(p, "u17", 2026) {
			t.Errorf("age %d entered u17", age)
		}
	}
}
