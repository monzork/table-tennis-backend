package bun_test

import (
	"context"
	"testing"
	"time"

	"table-tennis-backend/internal/domain/player"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"

	"github.com/google/uuid"
)

func newTestPlayer(t *testing.T, first, last, gender string) *player.Player {
	t.Helper()
	p, err := player.NewPlayer(uuid.NewString(), first, last, time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), gender, "NIC", "Managua", "")
	if err != nil {
		t.Fatalf("NewPlayer: %v", err)
	}
	return p
}

func TestPlayerRepository_SaveAndGetById(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	p := newTestPlayer(t, "John", "Doe", "M")
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.GetById(ctx, p.ID)
	if err != nil {
		t.Fatalf("GetById: %v", err)
	}
	if got.FirstName != "John" || got.LastName != "Doe" || got.SinglesElo != 1000 {
		t.Fatalf("unexpected player: %+v", got)
	}
}

func TestPlayerRepository_GetById_NotFound(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	if _, err := repo.GetById(ctx, uuid.NewString()); err == nil {
		t.Fatal("expected error for missing player, got nil")
	}
}

func TestPlayerRepository_GetById_InvalidID(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	if _, err := repo.GetById(ctx, "not-a-uuid"); err == nil {
		t.Fatal("expected error for invalid UUID, got nil")
	}
}

func TestPlayerRepository_Save_Upsert(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	p := newTestPlayer(t, "Jane", "Smith", "F")
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save: %v", err)
	}

	p.UpdateSinglesElo(1200)
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save (update): %v", err)
	}

	got, err := repo.GetById(ctx, p.ID)
	if err != nil {
		t.Fatalf("GetById: %v", err)
	}
	if got.SinglesElo != 1200 {
		t.Fatalf("expected updated elo 1200, got %d", got.SinglesElo)
	}
}

func TestPlayerRepository_Delete(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	p := newTestPlayer(t, "Del", "Ete", "M")
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := repo.Delete(ctx, p.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.GetById(ctx, p.ID); err == nil {
		t.Fatal("expected error after delete, got nil")
	}
}

func TestPlayerRepository_Delete_InvalidID(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	if err := repo.Delete(ctx, "bad-id"); err == nil {
		t.Fatal("expected error for invalid UUID, got nil")
	}
}

func TestPlayerRepository_GetAllSinglesAndDoubles(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	p1 := newTestPlayer(t, "Low", "Elo", "M")
	p1.SinglesElo = 900
	p1.DoublesElo = 1100
	p2 := newTestPlayer(t, "High", "Elo", "F")
	p2.SinglesElo = 1300
	p2.DoublesElo = 800

	if err := repo.Save(ctx, p1); err != nil {
		t.Fatalf("Save p1: %v", err)
	}
	if err := repo.Save(ctx, p2); err != nil {
		t.Fatalf("Save p2: %v", err)
	}

	singles, err := repo.GetAllSingles(ctx)
	if err != nil {
		t.Fatalf("GetAllSingles: %v", err)
	}
	if len(singles) != 2 || singles[0].ID != p2.ID {
		t.Fatalf("expected singles ordered desc by elo, got %+v", singles)
	}

	doubles, err := repo.GetAllDoubles(ctx)
	if err != nil {
		t.Fatalf("GetAllDoubles: %v", err)
	}
	if len(doubles) != 2 || doubles[0].ID != p1.ID {
		t.Fatalf("expected doubles ordered desc by elo, got %+v", doubles)
	}

	all, err := repo.GetAll(ctx)
	if err != nil {
		t.Fatalf("GetAll: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 players, got %d", len(all))
	}
}

func TestPlayerRepository_GetByIDs(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	p1 := newTestPlayer(t, "A", "One", "M")
	p2 := newTestPlayer(t, "B", "Two", "M")
	if err := repo.Save(ctx, p1); err != nil {
		t.Fatalf("Save p1: %v", err)
	}
	if err := repo.Save(ctx, p2); err != nil {
		t.Fatalf("Save p2: %v", err)
	}

	got, err := repo.GetByIDs(ctx, []string{p1.ID, p2.ID, "invalid-uuid"})
	if err != nil {
		t.Fatalf("GetByIDs: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 players, got %d", len(got))
	}

	empty, err := repo.GetByIDs(ctx, nil)
	if err != nil {
		t.Fatalf("GetByIDs (empty): %v", err)
	}
	if empty != nil {
		t.Fatalf("expected nil for empty ids, got %+v", empty)
	}

	onlyInvalid, err := repo.GetByIDs(ctx, []string{"not-a-uuid"})
	if err != nil {
		t.Fatalf("GetByIDs (only invalid): %v", err)
	}
	if onlyInvalid != nil {
		t.Fatalf("expected nil when no valid ids, got %+v", onlyInvalid)
	}
}

func TestPlayerRepository_SearchAndSearchForSelection(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	p1 := newTestPlayer(t, "Alice", "Wonderland", "F")
	p2 := newTestPlayer(t, "Bob", "Builder", "M")
	if err := repo.Save(ctx, p1); err != nil {
		t.Fatalf("Save p1: %v", err)
	}
	if err := repo.Save(ctx, p2); err != nil {
		t.Fatalf("Save p2: %v", err)
	}

	results, err := repo.Search(ctx, "alice")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 || results[0].ID != p1.ID {
		t.Fatalf("expected to find Alice, got %+v", results)
	}

	all, err := repo.Search(ctx, "")
	if err != nil {
		t.Fatalf("Search (empty query): %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 players for empty query, got %d", len(all))
	}

	none, err := repo.Search(ctx, "nonexistent")
	if err != nil {
		t.Fatalf("Search (no match): %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("expected 0 matches, got %d", len(none))
	}

	selection, err := repo.SearchForSelection(ctx, "bob", "M")
	if err != nil {
		t.Fatalf("SearchForSelection: %v", err)
	}
	if len(selection) != 1 || selection[0].ID != p2.ID {
		t.Fatalf("expected to find Bob, got %+v", selection)
	}

	wrongGender, err := repo.SearchForSelection(ctx, "bob", "F")
	if err != nil {
		t.Fatalf("SearchForSelection (wrong gender): %v", err)
	}
	if len(wrongGender) != 0 {
		t.Fatalf("expected 0 matches for wrong gender, got %d", len(wrongGender))
	}
}

func TestPlayerRepository_Search_AccentInsensitive(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	p1 := newTestPlayer(t, "José", "Muñoz", "M")
	p2 := newTestPlayer(t, "René", "Peña", "M")
	if err := repo.Save(ctx, p1); err != nil {
		t.Fatalf("Save p1: %v", err)
	}
	if err := repo.Save(ctx, p2); err != nil {
		t.Fatalf("Save p2: %v", err)
	}

	// Unaccented query should find accented names.
	results, err := repo.Search(ctx, "jose munoz")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 || results[0].ID != p1.ID {
		t.Fatalf("expected to find José Muñoz via unaccented query, got %+v", results)
	}

	// Accented query should still find accented names.
	results, err = repo.Search(ctx, "José")
	if err != nil {
		t.Fatalf("Search (accented query): %v", err)
	}
	if len(results) != 1 || results[0].ID != p1.ID {
		t.Fatalf("expected to find José via accented query, got %+v", results)
	}

	// Unaccented query should find "Peña" via SearchForSelection too.
	selection, err := repo.SearchForSelection(ctx, "pena", "M")
	if err != nil {
		t.Fatalf("SearchForSelection: %v", err)
	}
	if len(selection) != 1 || selection[0].ID != p2.ID {
		t.Fatalf("expected to find Peña via unaccented query, got %+v", selection)
	}
}

func TestPlayerRepository_SaveMultiple(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	if err := repo.SaveMultiple(ctx, nil); err != nil {
		t.Fatalf("SaveMultiple (empty): %v", err)
	}

	p1 := newTestPlayer(t, "Multi", "One", "M")
	p2 := newTestPlayer(t, "Multi", "Two", "F")
	if err := repo.SaveMultiple(ctx, []*player.Player{p1, p2}); err != nil {
		t.Fatalf("SaveMultiple: %v", err)
	}

	all, err := repo.GetAll(ctx)
	if err != nil {
		t.Fatalf("GetAll: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 players, got %d", len(all))
	}

	p1.LastName = "OneUpdated"
	if err := repo.SaveMultiple(ctx, []*player.Player{p1}); err != nil {
		t.Fatalf("SaveMultiple (update): %v", err)
	}
	got, err := repo.GetById(ctx, p1.ID)
	if err != nil {
		t.Fatalf("GetById: %v", err)
	}
	if got.LastName != "OneUpdated" {
		t.Fatalf("expected updated last name, got %q", got.LastName)
	}
}

func TestPlayerRepository_UpdateElo(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	if err := repo.UpdateElo(ctx, nil); err != nil {
		t.Fatalf("UpdateElo (empty): %v", err)
	}

	p := newTestPlayer(t, "Elo", "Player", "M")
	p.SecondName = "Middle"
	p.SecondLastName = "Second"
	p.WhatsAppNumber = "5555551234"
	p.NationalID = "001-123456-0001A"
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Simulate the Elo-update path: mutate only Elo on an otherwise-fresh
	// Player struct that doesn't carry the rest of the row's data.
	eloOnly := &player.Player{ID: p.ID, SinglesElo: 1234, DoublesElo: 1456}
	if err := repo.UpdateElo(ctx, []*player.Player{eloOnly}); err != nil {
		t.Fatalf("UpdateElo: %v", err)
	}

	got, err := repo.GetById(ctx, p.ID)
	if err != nil {
		t.Fatalf("GetById: %v", err)
	}
	if got.SinglesElo != 1234 || got.DoublesElo != 1456 {
		t.Fatalf("expected Elo updated, got singles=%d doubles=%d", got.SinglesElo, got.DoublesElo)
	}
	if got.SecondName != "Middle" || got.SecondLastName != "Second" || got.WhatsAppNumber != "5555551234" || got.NationalID != "001-123456-0001A" {
		t.Fatalf("expected non-Elo fields preserved by UpdateElo, got %+v", got)
	}
}

func TestPlayerRepository_UpdateElo_InvalidID(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	bad := &player.Player{ID: "not-a-uuid", SinglesElo: 1000, DoublesElo: 1000}
	if err := repo.UpdateElo(ctx, []*player.Player{bad}); err == nil {
		t.Fatal("expected error for invalid UUID, got nil")
	}
}

func TestPlayerRepository_UpdateEloForCategory(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	if err := repo.UpdateEloForCategory(ctx, "u13", nil); err != nil {
		t.Fatalf("UpdateEloForCategory (empty): %v", err)
	}

	p := newTestPlayer(t, "Bracket", "Player", "M")
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save: %v", err)
	}

	u13Only := &player.Player{ID: p.ID}
	u13Only.UpdateEloFor("u13", "singles", 1234)
	u13Only.UpdateEloFor("u13", "doubles", 1456)
	if err := repo.UpdateEloForCategory(ctx, "u13", []*player.Player{u13Only}); err != nil {
		t.Fatalf("UpdateEloForCategory: %v", err)
	}

	got, err := repo.GetById(ctx, p.ID)
	if err != nil {
		t.Fatalf("GetById: %v", err)
	}
	if got.EloFor("u13", "singles") != 1234 || got.EloFor("u13", "doubles") != 1456 {
		t.Fatalf("expected u13 Elo updated, got singles=%d doubles=%d", got.EloFor("u13", "singles"), got.EloFor("u13", "doubles"))
	}
	// Every other bracket, including Open, must be untouched by a u13 write.
	if got.SinglesElo != 1000 || got.DoublesElo != 1000 {
		t.Fatalf("expected Open Elo untouched, got singles=%d doubles=%d", got.SinglesElo, got.DoublesElo)
	}
	if got.EloFor("u11", "singles") != 1000 || got.EloFor("u15", "singles") != 1000 || got.EloFor("u17", "singles") != 1000 {
		t.Fatalf("expected every other bracket untouched, got %+v", got)
	}

	// "open" (and unrecognized categories) route to the same singles_elo/
	// doubles_elo columns as UpdateElo.
	openOnly := &player.Player{ID: p.ID}
	openOnly.UpdateEloFor("open", "singles", 1500)
	openOnly.UpdateEloFor("open", "doubles", 1600)
	if err := repo.UpdateEloForCategory(ctx, "open", []*player.Player{openOnly}); err != nil {
		t.Fatalf("UpdateEloForCategory (open): %v", err)
	}
	got, err = repo.GetById(ctx, p.ID)
	if err != nil {
		t.Fatalf("GetById: %v", err)
	}
	if got.SinglesElo != 1500 || got.DoublesElo != 1600 {
		t.Fatalf("expected Open Elo updated via ageCategory=open, got singles=%d doubles=%d", got.SinglesElo, got.DoublesElo)
	}
}

func TestPlayerRepository_UpdateEloForCategory_AllBrackets(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	for _, ageCategory := range []string{"u11", "u13", "u15", "u17"} {
		t.Run(ageCategory, func(t *testing.T) {
			p := newTestPlayer(t, "Bracket", ageCategory, "M")
			if err := repo.Save(ctx, p); err != nil {
				t.Fatalf("Save: %v", err)
			}

			update := &player.Player{ID: p.ID}
			update.UpdateEloFor(ageCategory, "singles", 1111)
			update.UpdateEloFor(ageCategory, "doubles", 1222)
			if err := repo.UpdateEloForCategory(ctx, ageCategory, []*player.Player{update}); err != nil {
				t.Fatalf("UpdateEloForCategory: %v", err)
			}

			got, err := repo.GetById(ctx, p.ID)
			if err != nil {
				t.Fatalf("GetById: %v", err)
			}
			if got.EloFor(ageCategory, "singles") != 1111 || got.EloFor(ageCategory, "doubles") != 1222 {
				t.Fatalf("expected %s Elo updated, got singles=%d doubles=%d", ageCategory, got.EloFor(ageCategory, "singles"), got.EloFor(ageCategory, "doubles"))
			}
			if got.SinglesElo != 1000 || got.DoublesElo != 1000 {
				t.Fatalf("expected Open Elo untouched, got singles=%d doubles=%d", got.SinglesElo, got.DoublesElo)
			}
		})
	}
}

func TestPlayerRepository_UpdateEloForCategory_InvalidID(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	bad := &player.Player{ID: "not-a-uuid"}
	if err := repo.UpdateEloForCategory(ctx, "u13", []*player.Player{bad}); err == nil {
		t.Fatal("expected error for invalid UUID, got nil")
	}
}

func TestPlayerRepository_UpdateInactivity(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	if err := repo.UpdateInactivity(ctx, nil); err != nil {
		t.Fatalf("UpdateInactivity (empty): %v", err)
	}

	p := newTestPlayer(t, "Rusty", "Player", "M")
	p.SecondName = "Middle"
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save: %v", err)
	}

	update := &player.Player{
		ID: p.ID, SinglesElo: 1900, DoublesElo: 1850, MissedFederatedTournaments: 4, Inactive: true,
		LostToInactivitySingles: 100, LostToInactivityDoubles: 50,
	}
	if err := repo.UpdateInactivity(ctx, []*player.Player{update}); err != nil {
		t.Fatalf("UpdateInactivity: %v", err)
	}

	got, err := repo.GetById(ctx, p.ID)
	if err != nil {
		t.Fatalf("GetById: %v", err)
	}
	if got.SinglesElo != 1900 || got.DoublesElo != 1850 || got.MissedFederatedTournaments != 4 || !got.Inactive {
		t.Fatalf("expected inactivity fields updated, got %+v", got)
	}
	if got.LostToInactivitySingles != 100 || got.LostToInactivityDoubles != 50 {
		t.Fatalf("expected lost-to-inactivity fields updated, got %+v", got)
	}
	if got.SecondName != "Middle" {
		t.Fatalf("expected non-inactivity fields preserved, got %+v", got)
	}

	bad := &player.Player{ID: "not-a-uuid"}
	if err := repo.UpdateInactivity(ctx, []*player.Player{bad}); err == nil {
		t.Fatal("expected error for invalid UUID, got nil")
	}
}

func TestPlayerRepository_SaveMultiple_InvalidID(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	bad := &player.Player{ID: "not-a-uuid", FirstName: "X", LastName: "Y"}
	if err := repo.SaveMultiple(ctx, []*player.Player{bad}); err == nil {
		t.Fatal("expected error for invalid UUID, got nil")
	}
}

func TestPlayerRepository_Save_InvalidID(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	bad := &player.Player{ID: "not-a-uuid", FirstName: "X", LastName: "Y"}
	if err := repo.Save(ctx, bad); err == nil {
		t.Fatal("expected error for invalid UUID, got nil")
	}
}

func TestPlayerRepository_GetAllSinglesAndDoubles_QueryError(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // pre-cancelled context forces the underlying query to fail

	if _, err := repo.GetAllSingles(ctx); err == nil {
		t.Fatal("expected error from GetAllSingles with a cancelled context")
	}
	if _, err := repo.GetAllDoubles(ctx); err == nil {
		t.Fatal("expected error from GetAllDoubles with a cancelled context")
	}
}

func TestPlayerRepository_GuardianAccountID_RoundTrip(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	accountID := uuid.NewString()
	p, err := player.NewGuardianChildPlayer(uuid.NewString(), accountID, "Kid", "Smith", time.Date(2012, 1, 1, 0, 0, 0, 0, time.UTC), "M", "NIC", "Managua")
	if err != nil {
		t.Fatalf("NewGuardianChildPlayer: %v", err)
	}

	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.GetById(ctx, p.ID)
	if err != nil {
		t.Fatalf("GetById: %v", err)
	}
	if got.GuardianAccountID == nil || *got.GuardianAccountID != accountID {
		t.Fatalf("expected GuardianAccountID %q round-tripped, got %+v", accountID, got.GuardianAccountID)
	}
}

func TestPlayerRepository_Save_NilGuardianAccountID(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	p := newTestPlayer(t, "No", "Guardian", "M")
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.GetById(ctx, p.ID)
	if err != nil {
		t.Fatalf("GetById: %v", err)
	}
	if got.GuardianAccountID != nil {
		t.Fatalf("expected nil GuardianAccountID, got %v", got.GuardianAccountID)
	}
}

func TestPlayerRepository_Save_InvalidGuardianAccountID(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	p := newTestPlayer(t, "Bad", "Guardian", "M")
	bad := "not-a-uuid"
	p.GuardianAccountID = &bad

	if err := repo.Save(ctx, p); err == nil {
		t.Fatal("expected error for invalid GuardianAccountID UUID")
	}
}

func TestPlayerRepository_GetByGuardianAccountID(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	accountID := uuid.NewString()
	otherAccountID := uuid.NewString()

	child1, _ := player.NewGuardianChildPlayer(uuid.NewString(), accountID, "Kid1", "Smith", time.Date(2012, 1, 1, 0, 0, 0, 0, time.UTC), "M", "NIC", "")
	child2, _ := player.NewGuardianChildPlayer(uuid.NewString(), accountID, "Kid2", "Smith", time.Date(2014, 1, 1, 0, 0, 0, 0, time.UTC), "F", "NIC", "")
	otherChild, _ := player.NewGuardianChildPlayer(uuid.NewString(), otherAccountID, "Other", "Kid", time.Date(2013, 1, 1, 0, 0, 0, 0, time.UTC), "M", "NIC", "")
	unlinked := newTestPlayer(t, "Adult", "Player", "M")

	for _, p := range []*player.Player{child1, child2, otherChild, unlinked} {
		if err := repo.Save(ctx, p); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}

	linked, err := repo.GetByGuardianAccountID(ctx, accountID)
	if err != nil {
		t.Fatalf("GetByGuardianAccountID: %v", err)
	}
	if len(linked) != 2 {
		t.Fatalf("expected 2 linked players, got %d: %+v", len(linked), linked)
	}

	none, err := repo.GetByGuardianAccountID(ctx, uuid.NewString())
	if err != nil {
		t.Fatalf("GetByGuardianAccountID: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("expected no players for unused account, got %d", len(none))
	}

	if _, err := repo.GetByGuardianAccountID(ctx, "not-a-uuid"); err == nil {
		t.Fatal("expected error for invalid account UUID")
	}
}

func TestPlayerRepository_SaveMultiple_GuardianAccountID(t *testing.T) {
	db := setupTestDB(t)
	repo := bunRepo.NewPlayerRepository(db)
	ctx := context.Background()

	accountID := uuid.NewString()
	child, _ := player.NewGuardianChildPlayer(uuid.NewString(), accountID, "Kid", "Smith", time.Date(2012, 1, 1, 0, 0, 0, 0, time.UTC), "M", "NIC", "")

	if err := repo.SaveMultiple(ctx, []*player.Player{child}); err != nil {
		t.Fatalf("SaveMultiple: %v", err)
	}

	got, err := repo.GetById(ctx, child.ID)
	if err != nil {
		t.Fatalf("GetById: %v", err)
	}
	if got.GuardianAccountID == nil || *got.GuardianAccountID != accountID {
		t.Fatalf("expected GuardianAccountID round-tripped via SaveMultiple, got %+v", got.GuardianAccountID)
	}
}

func TestPlayerRepository_FindByName(t *testing.T) {
	repo := bunRepo.NewPlayerRepository(setupTestDB(t))
	ctx := context.Background()

	p := newTestPlayer(t, "Ana", "Lopez", "F")
	p.SecondName, p.SecondLastName = "Maria", "Diaz"
	if err := repo.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	plain := newTestPlayer(t, "Ana", "Lopez", "F") // same first and last name, no second names
	if err := repo.Save(ctx, plain); err != nil {
		t.Fatal(err)
	}

	got, err := repo.FindByName(ctx, "ana", "maria", "lopez", "diaz", "")
	if err != nil || got == nil || got.ID != p.ID {
		t.Fatalf("full name: %v %v", got, err)
	}
	if got, err = repo.FindByName(ctx, "ANA", "", "LOPEZ", "", "nic"); err != nil || got == nil || got.ID != plain.ID {
		t.Fatalf("blank second names must match only the plain row: %v %v", got, err)
	}
	if got, err = repo.FindByName(ctx, "ana", "", "lopez", "", "ES"); err != nil || got != nil {
		t.Fatalf("another country must not match: %v %v", got, err)
	}
	if got, err = repo.FindByName(ctx, "nobody", "", "here", "", ""); err != nil || got != nil {
		t.Fatalf("unknown name: %v %v", got, err)
	}
}

func TestPlayerRepository_GetClaimed(t *testing.T) {
	repo := bunRepo.NewPlayerRepository(setupTestDB(t))
	ctx := context.Background()

	claimed := newTestPlayer(t, "Cla", "Imed", "M")
	acc := uuid.NewString()
	claimed.ClaimedByAccountID = &acc
	free := newTestPlayer(t, "Fre", "E", "M")
	for _, p := range []*player.Player{claimed, free} {
		if err := repo.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.GetClaimed(ctx)
	if err != nil || len(got) != 1 || got[0].ID != claimed.ID || got[0].ClaimedByAccountID == nil || *got[0].ClaimedByAccountID != acc {
		t.Fatalf("GetClaimed: %v %v", got, err)
	}
}
