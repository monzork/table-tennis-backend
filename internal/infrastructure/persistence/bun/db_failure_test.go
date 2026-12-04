package bun_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/domain/tournament"
	"table-tennis-backend/internal/infrastructure/identity"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
)

// failNth cancels the context of the n-th query.
type failNth struct{ n, seen atomic.Int64 }

func (f *failNth) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	if n := f.n.Load(); n > 0 && f.seen.Add(1) == n {
		c, cancel := context.WithCancel(ctx)
		cancel()
		return c
	}
	return ctx
}
func (f *failNth) AfterQuery(context.Context, *bun.QueryEvent) {}

// toleratesFailures lists operations that today carry on when one of their
// queries fails (they return partial data, or skip a best-effort step). It is a
// ratchet: nothing new may be added without deciding that is acceptable.
var toleratesFailures = map[string]bool{
	"events.GetAll": true, "events.GetByIDLite": true, "events.GetByID": true, "events.GetByTournamentID": true,
	"events.GetByParticipantID": true, "events.GetByPIN": true, "events.AddParticipant": true, "events.Update": true,
	"events.UpdateGroups": true, "events.Save": true, "parents.GetAll": true, "parents.GetByID": true,
	"parents.GetByIDDeep": true, "matches.GetAll": true, "matches.GetByID": true, "matches.ByParticipants": true,
	"matches.ResetMatch": true,
	// Writes that can leave data half-updated. Worth fixing.
	"matches.UpdateScore": true, "matches.FinishMatch": true, "matches.DoubleForfeit": true, "matches.FindOrCreate": true,
	"matches.UpdateSubSquads": true, "matches.DeleteMatches": true, "matches.DeleteByEvent": true,
	"events.RemoveParticipant": true, "events.Delete": true, "parents.Delete": true,
}

// Every other repository operation must report a failed query, whichever of
// its queries fails, and none may panic.
func TestRepositoriesSurfaceDatabaseFailures(t *testing.T) {
	idgen.Register(identity.NewUUIDGenerator())
	db := setupTestDB(t)
	ctx := context.Background()
	players := bunRepo.NewPlayerRepository(db)
	events := bunRepo.NewEventRepository(db)
	matches := bunRepo.NewMatchRepository(db, players)
	parents := bunRepo.NewTournamentRepository(db, events)

	var ps []*player.Player
	for i := 0; i < 8; i++ {
		p := &player.Player{ID: uuid.NewString(), FirstName: "F", LastName: "L", Gender: "M", Birthdate: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), SinglesElo: int16(1500 + i), DoublesElo: 1500}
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
	newEvent := func(kind string) *event.Event {
		e, err := event.NewEvent(uuid.NewString(), "E "+kind, kind, "groups_elimination", "open", "open", start, start.Add(time.Hour), nil, 2, ps, false)
		if err != nil {
			t.Fatal(err)
		}
		e.TournamentID = &parent.ID
		return e
	}
	e := newEvent("singles")
	parent.Events = []*event.Event{e}
	if err := parents.Save(ctx, parent); err != nil {
		t.Fatal(err)
	}
	team := &event.Team{ID: uuid.NewString(), EventID: e.ID, Name: "T"}
	if err := events.SaveTeam(ctx, team); err != nil {
		t.Fatal(err)
	}
	if err := events.AddPlayerToTeam(ctx, team.ID, ps[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := events.AddOfficial(ctx, e.ID, ps[7].ID, "1234"); err != nil {
		t.Fatal(err)
	}
	ref := ps[7].ID
	table := 1
	m := &event.Match{ID: uuid.NewString(), EventID: e.ID, MatchType: "singles", Stage: "group", Status: "in_progress", TableNumber: &table, RefereeID: &ref,
		TeamA: []*player.Player{ps[0]}, TeamB: []*player.Player{ps[1]}}
	if err := matches.Save(ctx, m); err != nil {
		t.Fatal(err)
	}
	rule := e.GetEffectiveStageRule("group")
	sets := []event.MatchSet{{Number: 1, ScoreA: 11, ScoreB: 3}, {Number: 2, ScoreA: 11, ScoreB: 4}, {Number: 3, ScoreA: 11, ScoreB: 5}}
	if err := matches.UpdateScore(ctx, m.ID, sets, rule, false); err != nil {
		t.Fatal(err)
	}

	accounts := bunRepo.NewAccountRepository(db)
	divisions := bunRepo.NewDivisionRepository(db)
	dash := bunRepo.NewDashboardRepository(db)
	hook := &failNth{}
	db.AddQueryHook(hook)
	mID := uuid.MustParse(m.ID)
	pid := ps[2].ID
	ops := []struct {
		name string
		run  func() error
	}{
		{"events.GetAll", func() error { _, err := events.GetAll(ctx); return err }},
		{"events.GetByIDLite", func() error { _, err := events.GetByIDLite(ctx, e.ID); return err }},
		{"events.GetByID", func() error { _, err := events.GetByID(ctx, e.ID); return err }},
		{"events.GetByTournamentID", func() error { _, err := events.GetByTournamentID(ctx, uuid.MustParse(parent.ID), true); return err }},
		{"events.GetByParticipantID", func() error { _, err := events.GetByParticipantID(ctx, ps[0].ID); return err }},
		{"events.GetPreviousEloSnapshots", func() error { _, err := events.GetPreviousEloSnapshots(ctx, "singles", "open"); return err }},
		{"events.GetPlacementHistory", func() error { _, err := events.GetPlacementHistoryByPlayerID(ctx, ps[0].ID); return err }},
		{"events.GetTournamentNumTables", func() error { _, err := events.GetTournamentNumTables(ctx, parent.ID); return err }},
		{"events.GetParticipantSnapshots", func() error { _, err := events.GetParticipantSnapshots(ctx, e.ID); return err }},
		{"events.GetParticipantPIN", func() error { _, err := events.GetParticipantPIN(ctx, e.ID, ps[0].ID); return err }},
		{"events.GetParticipantPINs", func() error { _, err := events.GetParticipantPINsByTournament(ctx, e.ID); return err }},
		{"events.GetByPIN", func() error { _, err := events.GetParticipantOrOfficialByPIN(ctx, e.ID, "1234"); return err }},
		{"events.GetOfficials", func() error { _, err := events.GetOfficials(ctx, e.ID); return err }},
		{"parents.GetAll", func() error { _, err := parents.GetAll(ctx); return err }},
		{"parents.GetByID", func() error { _, err := parents.GetByID(ctx, parent.ID); return err }},
		{"parents.GetByIDDeep", func() error { _, err := parents.GetByIDDeep(ctx, parent.ID); return err }},
		{"matches.GetModelByID", func() error { _, err := matches.GetModelByID(ctx, mID); return err }},
		{"matches.GetSets", func() error { _, err := matches.GetSets(ctx, m.ID); return err }},
		{"matches.CountUnfinished", func() error { _, err := matches.CountUnfinishedMatches(ctx, e.ID); return err }},
		{"matches.CountFinished", func() error { _, err := matches.CountFinishedMatches(ctx, e.ID); return err }},
		{"matches.HasStarted", func() error { _, err := matches.HasStartedOrFinishedMatches(ctx, e.ID); return err }},
		{"matches.GetAll", func() error { _, err := matches.GetAll(ctx); return err }},
		{"matches.OccupiedByTournament", func() error { _, err := matches.GetOccupiedTablesByTournament(ctx, parent.ID); return err }},
		{"matches.OccupiedByEvent", func() error { _, err := matches.GetOccupiedTablesByEvent(ctx, e.ID); return err }},
		{"matches.GetSubMatches", func() error { _, err := matches.GetSubMatches(ctx, m.ID); return err }},
		{"matches.GetByID", func() error { _, err := matches.GetByID(ctx, m.ID); return err }},
		{"matches.InProgressOnTable", func() error { _, err := matches.GetInProgressMatchOnTable(ctx, 1, e.ID, ""); return err }},
		{"matches.ByParticipants", func() error {
			_, err := matches.GetMatchByParticipants(ctx, e.ID, ps[0].ID, ps[1].ID, "group")
			return err
		}},
		{"matches.TableOccupied", func() error { _, err := matches.IsTableOccupiedByOtherMatch(ctx, uuid.NewString(), 1); return err }},
		{"accounts.GetByID", func() error { _, err := accounts.GetByID(ctx, uuid.NewString()); return err }},
		{"accounts.GetByIDs", func() error { _, err := accounts.GetByIDs(ctx, []string{uuid.NewString()}); return err }},
		{"accounts.GetByGoogleSub", func() error { _, err := accounts.GetByGoogleSub(ctx, "x"); return err }},
		{"accounts.GetByEmail", func() error { _, err := accounts.GetByEmail(ctx, "x@example.test"); return err }},
		{"divisions.GetAll", func() error { _, err := divisions.GetAll(ctx); return err }},
		{"divisions.GetById", func() error { _, err := divisions.GetById(ctx, uuid.NewString()); return err }},
		{"divisions.GetHoldSettings", func() error { _, err := divisions.GetHoldSettings(ctx); return err }},
		{"divisions.Delete", func() error { return divisions.Delete(ctx, uuid.NewString()) }},
		{"dashboard.Stats", func() error { _, err := dash.GetStats(ctx); return err }},
		{"dashboard.Countries", func() error { _, err := dash.GetPlayersByCountry(ctx); return err }},
		{"dashboard.Formats", func() error { _, err := dash.GetEventsByFormat(ctx); return err }},
		{"dashboard.Activity", func() error { _, err := dash.GetTournamentActivityByMonth(ctx); return err }},
		{"dashboard.Gainers", func() error { _, err := dash.GetTopEloGainers(ctx, 5); return err }},
		{"players.GetAllSingles", func() error { _, err := players.GetAllSingles(ctx); return err }},
		{"players.GetAllDoubles", func() error { _, err := players.GetAllDoubles(ctx); return err }},
		{"players.SinglesByGender", func() error { _, err := players.GetSinglesByGender(ctx, "M"); return err }},
		{"players.DoublesByGender", func() error { _, err := players.GetDoublesByGender(ctx, "M"); return err }},
		{"players.GetById", func() error { _, err := players.GetById(ctx, ps[0].ID); return err }},
		{"players.GetByIDs", func() error { _, err := players.GetByIDs(ctx, []string{ps[0].ID}); return err }},
		{"players.Search", func() error { _, err := players.Search(ctx, "F L"); return err }},
		{"players.SearchForSelection", func() error { _, err := players.SearchForSelection(ctx, "F", "M"); return err }},
		{"players.ByGuardian", func() error { _, err := players.GetByGuardianAccountID(ctx, uuid.NewString()); return err }},
		{"players.SaveMultiple", func() error { return players.SaveMultiple(ctx, ps[:2]) }},
		{"players.UpdateElo", func() error { return players.UpdateElo(ctx, ps[:2]) }},
		{"players.UpdateEloForCategory", func() error { return players.UpdateEloForCategory(ctx, "u11", ps[:2]) }},
		{"players.UpdateInactivity", func() error { return players.UpdateInactivity(ctx, ps[:2]) }},
		{"players.UpdateDivisionHolds", func() error { return players.UpdateDivisionHolds(ctx, ps[:2]) }},
		{"players.ApplyDivisionBuffer", func() error { return players.ApplyDivisionBuffer(ctx, 10) }},
		{"players.Save", func() error { return players.Save(ctx, ps[0]) }},
		{"players.Delete", func() error { return players.Delete(ctx, uuid.NewString()) }},
		{"events.AddParticipant", func() error { return events.AddParticipant(ctx, e.ID, pid, 1500, 1500) }},
		{"events.UpdateParticipantElo", func() error { return events.UpdateParticipantElo(ctx, e.ID, pid, 1, 1) }},
		{"events.UpdateParticipantEloBefore", func() error { return events.UpdateParticipantEloBefore(ctx, e.ID, pid, 1, 1) }},
		{"events.UpdateParticipantsElo", func() error { return events.UpdateParticipantsElo(ctx, e.ID, "open", ps[:2]) }},
		{"events.SavePlacements", func() error {
			return events.SavePlacementResults(ctx, e.ID, map[string]event.PlacementDetail{ps[0].ID: {}})
		}},
		{"events.AddOfficial", func() error { return events.AddOfficial(ctx, e.ID, ps[6].ID, "4321") }},
		{"events.RemoveOfficial", func() error { return events.RemoveOfficial(ctx, e.ID, ps[6].ID) }},
		{"events.Update", func() error { return events.Update(ctx, e) }},
		{"events.UpdateGroups", func() error { return events.UpdateGroups(ctx, e) }},
		{"events.UpdateEventIDBulk", func() error { return events.UpdateEventIDBulk(ctx, []string{e.ID}, parent.ID) }},
		{"events.Save", func() error { return events.Save(ctx, newEvent("doubles")) }},
		{"matches.UpdateMetadata", func() error { return matches.UpdateMetadata(ctx, m.ID, &ref, &table) }},
		{"matches.ProposeScore", func() error { return matches.ProposeScore(ctx, m.ID, sets, ps[0].ID, rule) }},
		{"matches.ClearProposal", func() error { return matches.ClearScoreProposal(ctx, m.ID) }},
		{"matches.ResetMatch", func() error { return matches.ResetMatch(ctx, m.ID) }},
		{"matches.UpdateScore", func() error { return matches.UpdateScore(ctx, m.ID, sets, rule, false) }},
		{"matches.FinishMatch", func() error {
			return matches.FinishMatch(ctx, event.FinishMatchCommand{MatchID: m.ID, WinnerTeam: "A"})
		}},
		{"matches.EloDeltas", func() error { return matches.UpdateEloDeltas(ctx, []event.EloDeltaUpdate{{MatchID: m.ID}}) }},
		{"matches.DoubleForfeit", func() error { return matches.DoubleForfeit(ctx, m.ID) }},
		{"matches.FindOrCreate", func() error {
			_, err := matches.FindOrCreateMatch(ctx, e.ID, ps[2].ID, ps[3].ID, "group", "singles")
			return err
		}},
		{"matches.CreateSubMatches", func() error {
			return matches.CreateSubMatches(ctx, event.CreateSubMatchesCommand{})
		}},
		{"matches.UpdateSubSquads", func() error {
			return matches.UpdateSubMatchSquads(ctx, event.UpdateSubMatchSquadsCommand{})
		}},
		{"matches.DeleteMatches", func() error { return matches.DeleteMatches(ctx, []string{m.ID}) }},
		{"matches.DeleteByEvent", func() error { return matches.DeleteByEvent(ctx, e.ID) }},
		{"events.RemoveParticipant", func() error { return events.RemoveParticipant(ctx, e.ID, pid) }},
		{"events.RemovePlayerFromTeam", func() error { return events.RemovePlayerFromTeam(ctx, team.ID, ps[0].ID) }},
		{"events.DeleteTeam", func() error { return events.DeleteTeam(ctx, team.ID) }},
		{"parents.Delete", func() error { return parents.Delete(ctx, parent.ID) }},
		{"events.Delete", func() error { return events.Delete(ctx, e.ID) }},
	}
	for _, op := range ops {
		for n := int64(1); n <= 60; n++ {
			hook.seen.Store(0)
			hook.n.Store(n)
			err := op.run()
			hook.n.Store(0)
			if hook.seen.Load() < n {
				break
			}
			if err == nil && !toleratesFailures[op.name] {
				t.Errorf("%s ignored the failure of query %d", op.name, n)
			}
		}
	}
}
