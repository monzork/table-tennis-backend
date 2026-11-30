package event

import (
	"testing"

	"table-tennis-backend/internal/domain/player"
)

func TestApplyEventElo_AddsAndReplacesOnlyThisEventsChange(t *testing.T) {
	change := NewEloChange(1000, 1000, 15.6, 0)
	if change.Singles != 16 || change.Doubles != 0 {
		t.Fatalf("unexpected change %+v", change)
	}

	// A sibling event already moved the rating from 1000 to 1030.
	p := &player.Player{ID: "p", SinglesElo: 1030, DoublesElo: 900}
	before := int16(1000)
	snap := ParticipantSnapshot{PlayerID: "p", EloBeforeSingles: &before}

	entry := ApplyEventElo(p, "open", snap, change)
	if p.SinglesElo != 1046 || entry.SinglesElo != 1016 || entry.DoublesElo != 900 {
		t.Fatalf("player %d, entry %d/%d", p.SinglesElo, entry.SinglesElo, entry.DoublesElo)
	}

	// Recalculated: the 16 already applied is taken back, 10 applied instead.
	after := entry.SinglesElo
	snap.EloAfterSingles = &after
	entry = ApplyEventElo(p, "open", snap, EloChange{Singles: 10})
	if p.SinglesElo != 1040 || entry.SinglesElo != 1010 {
		t.Errorf("player %d, entry %d", p.SinglesElo, entry.SinglesElo)
	}
}

func TestMarkMixedDivisions(t *testing.T) {
	ev := &Event{}
	if ev.MixesDivisions() {
		t.Error("a plain event does not mix divisions")
	}
	ev.MarkMixedDivisions()
	if !ev.MixesDivisions() {
		t.Error("expected the event to be marked")
	}
}
