package bun

import (
	"context"
	"fmt"

	"table-tennis-backend/internal/domain/event"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

func (r *MatchRepository) GetSubMatches(ctx context.Context, parentMatchID string) ([]*event.Match, error) {
	parentUUID, err := uuid.Parse(parentMatchID)
	if err != nil {
		return nil, err
	}

	var models []MatchModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&models).Where("team_match_id = ?", parentUUID).Order("round_number ASC").Scan(ctx); err != nil {
		return nil, err
	}

	return r.mapModelsToEntities(ctx, models)
}

// CreateSubMatches atomically creates the 5 sub-matches for a team match if they don't exist yet.
func (r *MatchRepository) CreateSubMatches(ctx context.Context, cmd event.CreateSubMatchesCommand) error {
	parentUUID, err := uuid.Parse(cmd.ParentMatchID)
	if err != nil {
		return err
	}
	tUUID, err := uuid.Parse(cmd.EventID)
	if err != nil {
		return err
	}

	if len(cmd.TeamAPlayers) == 0 || len(cmd.TeamBPlayers) == 0 {
		return fmt.Errorf("both teams must have players to create sub-matches")
	}

	p1A, _ := uuid.Parse(cmd.TeamAPlayers[0])
	p1B, _ := uuid.Parse(cmd.TeamBPlayers[0])

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		// Lock the tie so two concurrent requests can't both see "no rubbers
		// yet" and each insert a set of five.
		if err := r.lockTie(ctx, tx, parentUUID); err != nil {
			return err
		}
		// Idempotency: if subs already exist, do nothing
		count, err := countRows(ctx, tx.NewSelect().Model((*MatchModel)(nil)).Where("team_match_id = ?", parentUUID))
		if err != nil || count > 0 {
			return err
		}

		models := make([]MatchModel, event.RubbersPerTie)
		for order := 1; order <= event.RubbersPerTie; order++ {
			models[order-1] = MatchModel{
				ID:             uuid.New(),
				EventID:        tUUID,
				MatchType:      event.RubberType(cmd.TeamFormat, order),
				TeamAPlayer1ID: p1A,
				TeamBPlayer1ID: p1B,
				Status:         event.StatusScheduled,
				Stage:          cmd.Stage,
				RoundNumber:    order,
				TeamMatchID:    &parentUUID,
				Pin:            r.GenerateUniquePin(ctx),
			}
		}
		_, err = tx.NewInsert().Model(&models).Exec(ctx)
		return err
	})
}

// UpdateSubMatchSquads bulk-updates player assignments for all sub-matches of a team match.
func (r *MatchRepository) UpdateSubMatchSquads(ctx context.Context, cmd event.UpdateSubMatchSquadsCommand) error {
	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		for _, a := range cmd.Assignments {
			subUUID, err := uuid.Parse(a.SubMatchID)
			if err != nil {
				return err
			}
			p1A, _ := uuid.Parse(a.TeamAPlayer1ID)
			p1B, _ := uuid.Parse(a.TeamBPlayer1ID)

			var p2APtr, p2BPtr *uuid.UUID
			if a.TeamAPlayer2ID != "" {
				u, _ := uuid.Parse(a.TeamAPlayer2ID)
				p2APtr = &u
			}
			if a.TeamBPlayer2ID != "" {
				u, _ := uuid.Parse(a.TeamBPlayer2ID)
				p2BPtr = &u
			}

			_, err = tx.NewUpdate().Table("matches").
				Set("team_a_player_1_id = ?", p1A).
				Set("team_a_player_2_id = ?", p2APtr).
				Set("team_b_player_1_id = ?", p1B).
				Set("team_b_player_2_id = ?", p2BPtr).
				Where("id = ?", subUUID).
				Exec(ctx)
			if err != nil {
				return err
			}
		}
		return nil
	})
}
