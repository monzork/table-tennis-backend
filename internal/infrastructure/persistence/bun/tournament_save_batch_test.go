package bun_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/domain/tournament"
	"table-tennis-backend/internal/infrastructure/identity"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// inserts counts the INSERT statements a database runs.
type inserts struct{ n int }

func (*inserts) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context { return ctx }
func (h *inserts) AfterQuery(_ context.Context, q *bun.QueryEvent) {
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(q.Query)), "INSERT") {
		h.n++
	}
}

// One transaction is one connection, so its statements cannot overlap: saving a
// tournament has to send the same few statements however many events it holds.
func TestTournamentSaveBatchesAcrossEvents(t *testing.T) {
	idgen.Register(identity.NewUUIDGenerator())
	db := setupTestDB(t)
	ctx := context.Background()
	players := bunRepo.NewPlayerRepository(db)
	hook := &inserts{}
	counted := db.WithQueryHook(hook)
	parents := bunRepo.NewTournamentRepository(counted, bunRepo.NewEventRepository(counted))

	var ps []*player.Player
	for range 6 {
		p := &player.Player{ID: uuid.NewString(), FirstName: "F", LastName: "L", Gender: "M", Birthdate: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), SinglesElo: 1500, DoublesElo: 1500}
		if err := players.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		ps = append(ps, p)
	}
	start := time.Now()
	save := func(events int) (string, int) {
		parent, err := tournament.NewTournament(uuid.NewString(), "Parent", []string{"none"}, false, start, start.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		for range events {
			e, err := event.NewEvent(uuid.NewString(), "E", "singles", "groups_elimination", "open", "open", start, start.Add(time.Hour), nil, 2, ps, false)
			if err != nil {
				t.Fatal(err)
			}
			e.TournamentID = &parent.ID
			parent.Events = append(parent.Events, e)
		}
		before := hook.n
		if err := parents.Save(ctx, parent); err != nil {
			t.Fatal(err)
		}
		return parent.ID, hook.n - before
	}

	_, one := save(1)
	id, many := save(8)
	if one == 0 {
		t.Fatal("the hook saw no inserts, so this test would prove nothing")
	}
	if one != many {
		t.Errorf("1 event took %d inserts, 8 events %d", one, many)
	}

	var rows, distinctPINs int
	if err := db.NewRaw(`SELECT COUNT(*), COUNT(DISTINCT event_id || pin) FROM event_participants WHERE event_id IN (SELECT id FROM events WHERE tournament_id = ?)`, id).Scan(ctx, &rows, &distinctPINs); err != nil {
		t.Fatal(err)
	}
	if rows != 8*len(ps) || distinctPINs != rows {
		t.Errorf("participants stored %d (want %d), distinct pins per event %d", rows, 8*len(ps), distinctPINs)
	}
}

// A long list is cut into several statements instead of one enormous one.
func TestInsertBatchesLongLists(t *testing.T) {
	idgen.Register(identity.NewUUIDGenerator())
	db := setupTestDB(t)
	ctx := context.Background()
	parents := bunRepo.NewTournamentRepository(db, bunRepo.NewEventRepository(db))
	start := time.Now()
	parent, _ := tournament.NewTournament(uuid.NewString(), "Big", []string{"none"}, false, start, start.Add(time.Hour))
	e, err := event.NewEvent(uuid.NewString(), "E", "singles", "elimination", "open", "open", start, start.Add(time.Hour), nil, 2, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	e.TournamentID = &parent.ID
	players := bunRepo.NewPlayerRepository(db)
	for range 1005 {
		p := &player.Player{ID: uuid.NewString(), FirstName: "F", LastName: "L", Gender: "M", Birthdate: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), SinglesElo: 1500, DoublesElo: 1500}
		if err := players.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		e.Participants = append(e.Participants, p)
	}
	parent.Events = append(parent.Events, e)
	if err := parents.Save(ctx, parent); err != nil {
		t.Fatal(err)
	}
	n, err := db.NewSelect().TableExpr("event_participants").Where("event_id = ?", e.ID).Count(ctx)
	if err != nil || n != 1005 {
		t.Errorf("stored %d participants (err %v), want %d", n, err, 1005)
	}
}
