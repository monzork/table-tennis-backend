package bun_test

import (
	"context"
	"testing"
	"time"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/domain/tournament"
	"table-tennis-backend/internal/infrastructure/identity"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"

	"github.com/google/uuid"
)

func TestBatchQueries(t *testing.T) {
	idgen.Register(identity.NewUUIDGenerator())
	db := setupTestDB(t)
	ctx := context.Background()
	players := bunRepo.NewPlayerRepository(db)
	events := bunRepo.NewEventRepository(db)
	matches := bunRepo.NewMatchRepository(db, players)
	parents := bunRepo.NewTournamentRepository(db, events)

	var ps []*player.Player
	for range 4 {
		p := &player.Player{ID: uuid.NewString(), FirstName: "F", LastName: "L", Gender: "M", Birthdate: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), SinglesElo: 1500, DoublesElo: 1500}
		if err := players.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		ps = append(ps, p)
	}
	start := time.Now()
	parent, err := tournament.NewTournament(uuid.NewString(), "Parent", []string{"none"}, false, start, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, name := range []string{"One", "Two"} {
		e, err := event.NewEvent(uuid.NewString(), name, "singles", "elimination", "open", "open", start, start.Add(time.Hour), nil, 2, ps, false)
		if err != nil {
			t.Fatal(err)
		}
		e.TournamentID = &parent.ID
		parent.Events = append(parent.Events, e)
		ids = append(ids, e.ID)
	}
	if err := parents.Save(ctx, parent); err != nil {
		t.Fatal(err)
	}

	snaps, err := events.GetSnapshotsByEvents(ctx, ids)
	if err != nil || len(snaps[ids[0]]) != 4 || len(snaps[ids[1]]) != 4 {
		t.Errorf("snapshots=%v err=%v", snaps, err)
	}
	headers, err := parents.GetHeaders(ctx, []string{parent.ID})
	if err != nil || len(headers) != 1 || headers[0].Name != "Parent" {
		t.Errorf("headers=%v err=%v", headers, err)
	}
	// Nothing asked for, nothing queried.
	if s, err := events.GetSnapshotsByEvents(ctx, nil); err != nil || len(s) != 0 {
		t.Error("empty snapshots", s, err)
	}
	if h, err := parents.GetHeaders(ctx, nil); err != nil || h != nil {
		t.Error("empty headers", h, err)
	}
	if err := matches.SaveAll(ctx, nil); err != nil {
		t.Error(err)
	}

	var batch []*event.Match
	for range 200 {
		batch = append(batch, &event.Match{ID: uuid.NewString(), EventID: ids[0], MatchType: "singles", Stage: "final", Status: "scheduled",
			TeamA: []*player.Player{ps[0]}, TeamB: []*player.Player{ps[1]}})
	}
	batch[0].Pin = "0001" // an existing PIN is kept
	if err := matches.SaveAll(ctx, batch); err != nil {
		t.Fatal(err)
	}
	pins := map[string]bool{}
	for _, m := range batch {
		pins[m.Pin] = true
	}
	stored, err := matches.GetState(ctx, batch[199].ID)
	if len(pins) != len(batch) || batch[0].Pin != "0001" || err != nil || stored.Pin != batch[199].Pin {
		t.Errorf("distinct pins=%d err=%v", len(pins), err)
	}
	if err := matches.SaveAll(ctx, []*event.Match{{ID: "nope"}}); err == nil {
		t.Error("expected an error for a bad match")
	}
}
