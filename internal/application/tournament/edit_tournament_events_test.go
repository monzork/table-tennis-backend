package tournament_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	_ "modernc.org/sqlite"

	"table-tennis-backend/internal/application/tournament"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentdomain "table-tennis-backend/internal/domain/tournament"
	"table-tennis-backend/internal/infrastructure/identity"
	repo "table-tennis-backend/internal/infrastructure/persistence/bun"
)

// failNth fails the n-th query after being armed.
type failNth struct{ left atomic.Int64 }

func (f *failNth) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	if f.left.Add(-1) == 0 {
		c, cancel := context.WithCancel(ctx)
		cancel()
		return c
	}
	return ctx
}
func (f *failNth) AfterQuery(context.Context, *bun.QueryEvent) {}

func editDB(t *testing.T) (*bun.DB, *failNth) {
	t.Helper()
	idgen.Register(identity.NewUUIDGenerator())
	dsn := "file:" + uuid.NewString() + "?mode=memory&cache=shared"
	raw, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	// A cancelled query can drop raw's only connection, which would take the
	// in-memory database with it; a second handle keeps it alive.
	keeper, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := keeper.Ping(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { keeper.Close() })
	raw.SetMaxOpenConns(1)
	db := bun.NewDB(raw, sqlitedialect.New())
	t.Cleanup(func() { db.Close() })
	db.RegisterModel((*repo.EventParticipantModel)(nil), (*repo.GroupParticipantModel)(nil), (*repo.TeamPlayerModel)(nil))
	for _, m := range []any{
		(*repo.TournamentModel)(nil), (*repo.EventModel)(nil), (*repo.PlayerModel)(nil), (*repo.MatchModel)(nil), (*repo.MatchSetModel)(nil),
		(*repo.StageRuleModel)(nil), (*repo.RuleModel)(nil), (*repo.EventParticipantModel)(nil), (*repo.GroupModel)(nil),
		(*repo.GroupParticipantModel)(nil), (*repo.TeamModel)(nil), (*repo.TeamPlayerModel)(nil), (*repo.EventOfficialModel)(nil), (*repo.DivisionModel)(nil),
	} {
		if _, err := db.NewCreateTable().Model(m).IfNotExists().Exec(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	hook := &failNth{}
	db.AddQueryHook(hook) //nolint:staticcheck // must hook this db, WithQueryHook returns a copy
	return db, hook
}

func TestEditTournamentEventsUseCase(t *testing.T) {
	ctx := context.Background()
	db, hook := editDB(t)
	events := repo.NewEventRepository(db)
	parents := repo.NewTournamentRepository(db, events)
	players := repo.NewPlayerRepository(db)
	matches := repo.NewMatchRepository(db, players)
	uc := tournament.NewEditTournamentEventsUseCase(parents, events, matches)

	day := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	parent, err := tournamentdomain.NewTournament(uuid.NewString(), "Cup", []string{"none"}, true, day, day)
	if err != nil {
		t.Fatal(err)
	}
	if err := parents.Save(ctx, parent); err != nil {
		t.Fatal(err)
	}
	load := func() map[string]*eventdomain.Event {
		p, err := parents.GetByID(ctx, parent.ID)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]*eventdomain.Event{}
		for _, e := range p.Events {
			out[e.Type+" "+e.EventCategory+" "+e.AgeCategory] = e
		}
		return out
	}
	keep := tournament.EditEventsCommand{TournamentID: parent.ID, SkipElo: true, Youth: []string{"u13"}}

	cmd := keep
	cmd.Add = []string{"doublesMen", "teamsWomen"}
	if err := uc.Execute(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	got := load()
	if len(got) != 4 || got["doubles men open"].Format != "elimination" || got["teams women open"].Format != "round_robin" {
		t.Fatalf("created: %v", got)
	}

	// Put two players in the boys' event so it has groups to redraw.
	boys, err := events.GetByID(ctx, got["singles men u13"].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A", "B"} {
		p := &playerDomain.Player{ID: uuid.NewString(), FirstName: name, LastName: name, Gender: "M", Country: "NIC", Birthdate: time.Date(2014, 1, 1, 0, 0, 0, 0, time.UTC)}
		if err := players.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		boys.Participants = append(boys.Participants, p)
	}
	if err := events.Update(ctx, boys); err != nil {
		t.Fatal(err)
	}

	change := keep
	change.Name, change.StartDate, change.EndDate, change.NumTables = "Copa", "2026-12-04", "2026-12-06", 8
	change.Changes = []tournament.EventChange{{ID: boys.ID, Format: "round_robin", GroupPassCount: 3}, {ID: got["doubles men open"].ID, Remove: true}}
	// Every failed query must surface rather than be taken as success.
	for n := 1; n <= 12; n++ {
		hook.left.Store(int64(n))
		_ = uc.Execute(ctx, change)
		hook.left.Store(int64(0))
	}
	if err := uc.Execute(ctx, change); err != nil {
		t.Fatal(err)
	}
	after, err := events.GetByID(ctx, boys.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Format != "round_robin" || after.GroupPassCount != 3 || len(after.Participants) != 2 || len(after.Groups) != 1 || !strings.HasPrefix(after.Name, "Copa - ") || after.NumTables != 8 || after.EndDate.Day() != 6 {
		t.Errorf("changed: %+v", after)
	}

	for want, bad := range map[error]func(*tournament.EditEventsCommand){
		tournament.ErrEventNotEmpty:                func(c *tournament.EditEventsCommand) { c.Youth = nil },
		tournament.ErrInvalidDivision:              func(c *tournament.EditEventsCommand) { c.SkipElo = false },
		tournamentdomain.ErrInvalidTournamentDates: func(c *tournament.EditEventsCommand) { c.StartDate, c.EndDate = "2026-12-09", "2026-12-01" },
	} {
		c := keep
		bad(&c)
		if err := uc.Execute(ctx, c); !errors.Is(err, want) {
			t.Errorf("want %v, got %v", want, err)
		}
	}

	after.ManualSeedingLocked = true
	if err := events.Update(ctx, after); err != nil {
		t.Fatal(err)
	}
	c := keep
	c.Changes = []tournament.EventChange{{ID: after.ID, Format: "elimination"}}
	if err := uc.Execute(ctx, c); !errors.Is(err, tournament.ErrEventHasPlay) {
		t.Errorf("locked: %v", err)
	}
	after.Status = "finished"
	if err := events.Update(ctx, after); err != nil {
		t.Fatal(err)
	}
	c = keep
	c.SkipElo, c.DivisionIDs = false, []string{uuid.NewString()}
	if err := uc.Execute(ctx, c); !errors.Is(err, tournament.ErrRankingHasPlay) {
		t.Errorf("finished ranking: %v", err)
	}
}
