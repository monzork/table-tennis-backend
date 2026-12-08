package bun

import (
	"context"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Children of an event are filtered through a subquery rather than a list of IDs
// from an earlier query, so that every read can start at once.

func rosterReads(db bun.IDB, eventID uuid.UUID, participants *[]EventParticipantModel, teams *[]TeamModel, teamPlayers *[]TeamPlayerModel) []readFunc {
	teamIDs := db.NewSelect().Model((*TeamModel)(nil)).Column("id").Where("event_id = ?", eventID)
	return []readFunc{
		func(ctx context.Context) error {
			return db.NewSelect().Model(participants).Relation("Player").Where("?TableAlias.event_id = ?", eventID).Scan(ctx)
		},
		func(ctx context.Context) error {
			return db.NewSelect().Model(teams).Where("event_id = ?", eventID).OrderExpr("name ASC").Scan(ctx)
		},
		func(ctx context.Context) error {
			return db.NewSelect().Model(teamPlayers).Relation("Player").Where("team_player_model.team_id IN (?)", teamIDs).Scan(ctx)
		},
	}
}

func attachTeamPlayers(teams []TeamModel, teamPlayers []TeamPlayerModel) {
	byTeam := make(map[uuid.UUID][]TeamPlayerModel, len(teams))
	for _, tp := range teamPlayers {
		byTeam[tp.TeamID] = append(byTeam[tp.TeamID], tp)
	}
	for i := range teams {
		teams[i].TeamPlayers = byTeam[teams[i].ID]
	}
}
