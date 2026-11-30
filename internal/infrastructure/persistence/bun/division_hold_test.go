package bun_test

import (
	"context"
	"testing"

	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/player"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
)

func TestDivisionHold_EntrySnapshotOutlivesPlayerChanges(t *testing.T) {
	f := newMatchTestFixture(t)
	ctx := context.Background()
	p := f.players[0]

	hold := func(floor, protection int16) {
		p.DivisionFloor, p.DivisionProtection = floor, protection
		if err := f.playerRepo.UpdateDivisionHolds(ctx, []*player.Player{p}); err != nil {
			t.Fatalf("UpdateDivisionHolds: %v", err)
		}
	}
	entryFloor := func(eventID string) int16 {
		ev, err := f.eventRepo.GetByID(ctx, eventID)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		for _, got := range ev.Participants {
			if got.ID == p.ID {
				return got.DivisionFloor
			}
		}
		t.Fatal("player not in event")
		return 0
	}

	hold(1300, 2)
	stored, err := f.playerRepo.GetById(ctx, p.ID)
	if err != nil || stored.DivisionFloor != 1300 || stored.DivisionProtection != 2 {
		t.Fatalf("hold not persisted: %+v %v", stored, err)
	}

	// The fixture event was entered before the promotion.
	if got := entryFloor(f.tournament.ID); got != 0 {
		t.Errorf("earlier entry must not pick up the hold, got %d", got)
	}

	later := newBareEvent(t, "After promotion", []*player.Player{stored})
	if err := f.eventRepo.Save(ctx, later); err != nil {
		t.Fatalf("Save: %v", err)
	}
	hold(0, 0)
	if got := entryFloor(later.ID); got != 1300 {
		t.Errorf("entry must keep the hold it was made with, got %d", got)
	}
	if err := f.eventRepo.Update(ctx, later); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got := entryFloor(later.ID); got != 1300 {
		t.Errorf("editing the event must keep the entry's hold, got %d", got)
	}
}

func TestDivisionHoldSettings_GlobalRowAndHeldPlayers(t *testing.T) {
	f := newMatchTestFixture(t)
	ctx := context.Background()
	repo := bunRepo.NewDivisionRepository(f.matchRepo.DB())

	got, err := repo.GetHoldSettings(ctx)
	if err != nil || got != division.DefaultHoldSettings() {
		t.Fatalf("expected defaults without a row, got %+v %v", got, err)
	}

	held := f.players[0]
	held.DivisionFloor = 1300
	if err := f.playerRepo.UpdateDivisionHolds(ctx, []*player.Player{held}); err != nil {
		t.Fatalf("UpdateDivisionHolds: %v", err)
	}
	for _, buffer := range []int16{60, 25} { // insert, then update
		want := division.HoldSettings{ProtectionTournaments: 3, RelegationBuffer: buffer}
		if err := repo.SaveHoldSettings(ctx, want); err != nil {
			t.Fatalf("SaveHoldSettings: %v", err)
		}
		if err := f.playerRepo.ApplyDivisionBuffer(ctx, buffer); err != nil {
			t.Fatalf("ApplyDivisionBuffer: %v", err)
		}
		if got, err := repo.GetHoldSettings(ctx); err != nil || got != want {
			t.Fatalf("got %+v %v, want %+v", got, err, want)
		}
		stored, err := f.playerRepo.GetById(ctx, held.ID)
		if err != nil || stored.DivisionBuffer != buffer {
			t.Fatalf("held player must follow the buffer, got %+v %v", stored, err)
		}
	}
}
