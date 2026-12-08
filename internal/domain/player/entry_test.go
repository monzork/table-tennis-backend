package player_test

import (
	"testing"

	"table-tennis-backend/internal/domain/player"
)

func TestUseEntryRatings(t *testing.T) {
	p := &player.Player{SinglesElo: 1500, DoublesElo: 1400}
	entry := int16(1200)
	p.UseEntryRatings(&entry, nil)
	if p.SinglesElo != 1200 || p.DoublesElo != 1400 {
		t.Errorf("got %d/%d", p.SinglesElo, p.DoublesElo)
	}
	p.UseEntryRatings(nil, &entry)
	if p.DoublesElo != 1200 {
		t.Error("doubles entry rating ignored")
	}
}
