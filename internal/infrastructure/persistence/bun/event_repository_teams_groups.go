package bun

import (
	"context"

	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/event"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

func (r *EventRepository) UpdateGroups(ctx context.Context, t *event.Event) error {
	tID, err := uuid.Parse(t.ID)
	if err != nil {
		return err
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {

		// Scrub existing groups and group participants
		if _, err := tx.NewDelete().TableExpr("group_participants").Where("group_id IN (SELECT id FROM groups WHERE event_id = ?)", tID).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().TableExpr("groups").Where("event_id = ?", tID).Exec(ctx); err != nil {
			return err
		}

		// Refresh groups and group participants in bulk
		if len(t.Groups) > 0 {
			groupModels := make([]GroupModel, len(t.Groups))
			var gpModels []GroupParticipantModel
			for i, g := range t.Groups {
				gID, err := uuid.Parse(g.ID)
				if err != nil {
					return err
				}
				groupModels[i] = GroupModel{
					ID:      gID,
					EventID: tID,
					Name:    g.Name,
				}
				for idx, p := range g.Players {
					pID, err := uuid.Parse(p.ID)
					if err != nil {
						return err
					}
					gpModels = append(gpModels, GroupParticipantModel{
						GroupID:  gID,
						PlayerID: pID,
						Position: idx,
					})
				}
			}
			if _, err = tx.NewInsert().Model(&groupModels).Exec(ctx); err != nil {
				return err
			}
			if len(gpModels) > 0 {
				if _, err = tx.NewInsert().Model(&gpModels).Exec(ctx); err != nil {
					return err
				}
			}
		}

		return nil
	})
}

func (r *EventRepository) SaveTeam(ctx context.Context, team *event.Team) error {
	tID, err := uuid.Parse(team.EventID)
	if err != nil {
		return err
	}
	teamID, err := uuid.Parse(team.ID)
	if err != nil {
		return err
	}

	tmModel := &TeamModel{
		ID:      teamID,
		EventID: tID,
		Name:    team.Name,
	}
	_, err = ExtractDB(ctx, r.db).NewInsert().Model(tmModel).Exec(ctx)
	return err
}

func (r *EventRepository) DeleteTeam(ctx context.Context, idStr string) error {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewDelete().Model((*TeamModel)(nil)).Where("id = ?", id).Exec(ctx)
	return err
}

func (r *EventRepository) AddPlayerToTeam(ctx context.Context, teamIDStr string, playerIDStr string) error {
	teamID, err := uuid.Parse(teamIDStr)
	if err != nil {
		return err
	}
	playerID, err := uuid.Parse(playerIDStr)
	if err != nil {
		return err
	}

	var tm TeamModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&tm).Where("id = ?", teamID).Scan(ctx); err != nil {
		return err
	}

	t, err := r.GetByID(ctx, tm.EventID.String())
	if err != nil {
		return err
	}

	var pm PlayerModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&pm).Where("id = ?", playerID).Scan(ctx); err != nil {
		return err
	}

	if t.EventCategory == "women" && pm.Gender != "F" {
		return errs.Invalid("Only female athletes are allowed in women's events")
	}
	if t.EventCategory == "men" && pm.Gender != "M" {
		return errs.Invalid("Only male athletes are allowed in men's events")
	}

	var currentTeam *event.Team
	for _, team := range t.Teams {
		if team.ID == teamIDStr {
			currentTeam = team
		}
		// Check if player is already in ANY team in this event
		for _, p := range team.Players {
			if p.ID == playerIDStr {
				return errs.Invalid("player is already registered in another team for this event")
			}
		}
	}

	if t.Type == "doubles" || t.Type == "mixed_doubles" {
		if currentTeam != nil && len(currentTeam.Players) >= 2 {
			return errs.Invalid("doubles teams can only have a maximum of two players")
		}
	}

	if t.Type == "mixed_doubles" {
		if currentTeam != nil && len(currentTeam.Players) == 1 {
			if currentTeam.Players[0].Gender == pm.Gender {
				return errs.Invalid("mixed doubles teams must consist of one male and one female player")
			}
		}
	}

	tpModel := &TeamPlayerModel{
		TeamID:   teamID,
		PlayerID: playerID,
	}
	_, err = ExtractDB(ctx, r.db).NewInsert().Model(tpModel).Exec(ctx)
	return err
}

func (r *EventRepository) RemovePlayerFromTeam(ctx context.Context, teamIDStr string, playerIDStr string) error {
	teamID, err := uuid.Parse(teamIDStr)
	if err != nil {
		return err
	}
	playerID, err := uuid.Parse(playerIDStr)
	if err != nil {
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewDelete().Model((*TeamPlayerModel)(nil)).Where("team_id = ? AND player_id = ?", teamID, playerID).Exec(ctx)
	return err
}
