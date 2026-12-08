package bun

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
)

func TestGetState(t *testing.T) {
	sqldb, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, sqlitedialect.New())
	ctx := context.Background()
	if _, err := db.NewCreateTable().Model((*MatchModel)(nil)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	winner, table := "B", 3
	partner, referee := uuid.New(), uuid.New()
	row := &MatchModel{ID: uuid.New(), EventID: uuid.New(), MatchType: "doubles", Status: "finished", Stage: "final",
		TeamAPlayer1ID: uuid.New(), TeamAPlayer2ID: &partner, TeamBPlayer1ID: uuid.New(),
		WinnerTeam: &winner, TableNumber: &table, RefereeID: &referee}
	if _, err := db.NewInsert().Model(row).Exec(ctx); err != nil {
		t.Fatal(err)
	}

	repo := NewMatchRepository(db, nil)
	got, err := repo.GetState(ctx, row.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if got.EventID != row.EventID.String() || got.WinnerTeam != "B" || *got.TableNumber != 3 || *got.RefereeID != referee.String() ||
		len(got.TeamA) != 2 || got.TeamA[1].ID != partner.String() || len(got.TeamB) != 1 || got.TeamMatchID != nil {
		t.Errorf("unexpected state: %+v", got)
	}
	for _, bad := range []string{"nope", uuid.NewString()} {
		if _, err := repo.GetState(ctx, bad); err == nil {
			t.Errorf("%s: expected an error", bad)
		}
	}
}
