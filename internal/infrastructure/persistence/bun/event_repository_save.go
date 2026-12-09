package bun

import (
	"context"
	"table-tennis-backend/internal/domain/pin"

	"table-tennis-backend/internal/domain/event"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

func (r *EventRepository) Save(ctx context.Context, t *event.Event) error {
	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {

		if err := r.saveTx(ctx, tx, t); err != nil {
			return err
		}
		return nil
	})
}

func (r *EventRepository) SaveTx(ctx context.Context, tx bun.IDB, t *event.Event) error {
	return r.saveTx(ctx, tx, t)
}

func (r *EventRepository) saveTx(ctx context.Context, tx bun.IDB, t *event.Event) error {
	return r.SaveAllTx(ctx, tx, []*event.Event{t})
}

// insertBatch is how many rows one INSERT carries; bun writes the values into
// the statement, so this only keeps a single statement a sensible size.
const insertBatch = 1000

// insertAll inserts rows with as few statements as it can.
func insertAll[M any](ctx context.Context, tx bun.IDB, rows []M) error {
	for len(rows) > 0 {
		batch := rows[:min(len(rows), insertBatch)]
		if _, err := tx.NewInsert().Model(&batch).Exec(ctx); err != nil {
			return err
		}
		rows = rows[len(batch):]
	}
	return nil
}

// eventModel is the row an event is stored as.
func eventModel(t *event.Event) (*EventModel, error) {
	id, err := uuid.Parse(t.ID)
	if err != nil {
		return nil, err
	}
	var tournamentID *uuid.UUID
	if t.TournamentID != nil {
		uid, err := uuid.Parse(*t.TournamentID)
		if err != nil {
			return nil, err
		}
		tournamentID = &uid
	}
	return &EventModel{
		ID:     id,
		Name:   t.Name,
		Type:   t.Type,
		Format: t.Format,

		Status:                t.Status,
		EventCategory:         t.EventCategory,
		AgeCategory:           t.AgeCategory,
		StartDate:             t.StartDate,
		EndDate:               t.EndDate,
		GroupCount:            t.GroupCount,
		GroupPassCount:        t.GroupPassCount,
		LosersGroupPassCount:  t.LosersGroupPassCount,
		BestExtraQualifiers:   t.BestExtraQualifiers,
		KnockoutFillSize:      t.KnockoutFillSize,
		RegistrationOpen:      t.RegistrationOpen,
		TournamentID:          tournamentID,
		SkipElo:               t.SkipElo,
		TeamFormat:            t.TeamFormat,
		WinnerName:            t.WinnerName,
		NumTables:             t.NumTables,
		HasThirdPlaceMatch:    t.HasThirdPlaceMatch,
		KnockoutBracketsCount: t.KnockoutBracketsCount,
		Metrics:               t.Metrics,
		ManualSeedingLocked:   t.ManualSeedingLocked,
		SkipDivisionSplit:     t.SkipDivisionSplit,
		UseGenderDivisions:    t.UseGenderDivisions,
	}, nil
}

// SaveAllTx stores events with everything that hangs off them in a fixed handful of
// statements, however many events there are: one transaction is one connection, so
// its statements cannot overlap, and the only way to make saving faster is to send less.
//
// Each participant's EloBefore is seeded from whichever Elo pool the event's age
// category dictates (see player.Player.EloFor), not always the Open rating, since
// FinishTournamentUseCase falls back to this snapshot as the frozen start-of-event
// rating when computing match deltas. PINs are unique within an event.
func (r *EventRepository) SaveAllTx(ctx context.Context, tx bun.IDB, events []*event.Event) error {
	var (
		eventModels []EventModel
		partModels  []EventParticipantModel
		groupModels []GroupModel
		gpModels    []GroupParticipantModel
		rules       []event.StageRule
		teamModels  []TeamModel
		tpModels    []TeamPlayerModel
	)
	for _, t := range events {
		model, err := eventModel(t)
		if err != nil {
			return err
		}
		eventModels = append(eventModels, *model)

		usedPINs := make(map[string]bool)
		for _, p := range t.Participants {
			pID, err := uuid.Parse(p.ID)
			if err != nil {
				return err
			}
			eloBeforeSingles := p.EloFor(t.AgeCategory, "singles")
			eloBeforeDoubles := p.EloFor(t.AgeCategory, "doubles")
			partModels = append(partModels, EventParticipantModel{
				EventID:          model.ID,
				PlayerID:         pID,
				Pin:              pin.UniqueInBatch(usedPINs),
				EloBeforeSingles: &eloBeforeSingles,
				EloBeforeDoubles: &eloBeforeDoubles,
				DivisionFloor:    p.EntryDivisionFloor(t.AgeCategory),
			})
		}

		for _, g := range t.Groups {
			gID, err := uuid.Parse(g.ID)
			if err != nil {
				return err
			}
			groupModels = append(groupModels, GroupModel{ID: gID, EventID: model.ID, Name: g.Name})
			for _, p := range g.Players {
				pID, err := uuid.Parse(p.ID)
				if err != nil {
					return err
				}
				gpModels = append(gpModels, GroupParticipantModel{GroupID: gID, PlayerID: pID})
			}
		}

		rules = append(rules, t.StageRules...)

		for _, team := range t.Teams {
			teamID, err := uuid.Parse(team.ID)
			if err != nil {
				return err
			}
			teamModels = append(teamModels, TeamModel{ID: teamID, EventID: model.ID, Name: team.Name})
			for _, p := range team.Players {
				pID, err := uuid.Parse(p.ID)
				if err != nil {
					return err
				}
				tpModels = append(tpModels, TeamPlayerModel{TeamID: teamID, PlayerID: pID})
			}
		}
	}

	// Parents before the rows that point at them.
	if err := insertAll(ctx, tx, eventModels); err != nil {
		return err
	}
	if err := insertAll(ctx, tx, partModels); err != nil {
		return err
	}
	if err := insertAll(ctx, tx, groupModels); err != nil {
		return err
	}
	if err := insertAll(ctx, tx, gpModels); err != nil {
		return err
	}
	if err := saveStageRules(ctx, tx, rules); err != nil {
		return err
	}
	if err := insertAll(ctx, tx, teamModels); err != nil {
		return err
	}
	return insertAll(ctx, tx, tpModels)
}

func (r *EventRepository) Update(ctx context.Context, t *event.Event) error {
	tID, err := uuid.Parse(t.ID)
	if err != nil {
		return err
	}

	model, err := eventModel(t)
	if err != nil {
		return err
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {

		_, err = tx.NewUpdate().Model(model).WherePK().Column("name", "type", "format", "event_category", "age_category", "status", "start_date", "end_date", "group_count", "group_pass_count", "losers_group_pass_count", "best_extra_qualifiers", "knockout_fill_size", "registration_open", "tournament_id", "skip_elo", "team_format", "winner_name", "num_tables", "has_third_place_match", "knockout_brackets_count", "metrics", "manual_seeding_locked", "skip_division_split").Exec(ctx)
		if err != nil {
			return err
		}

		// Load existing participant PINs and Elo snapshots BEFORE scrubbing, so we can re-assign them after re-insert
		existingPINs := make(map[string]string)
		existingEloBeforeSingles := make(map[string]*int16)
		existingEloBeforeDoubles := make(map[string]*int16)
		existingEloAfterSingles := make(map[string]*int16)
		existingEloAfterDoubles := make(map[string]*int16)
		existingPlacement := make(map[string]*string)
		existingPlacementBonusElo := make(map[string]*float64)
		existingDivisionFloor := make(map[string]int16)
		{
			var existingParts []EventParticipantModel
			if err := tx.NewSelect().Model(&existingParts).Column("player_id", "pin", "elo_before_singles", "elo_before_doubles", "elo_after_singles", "elo_after_doubles", "placement", "placement_bonus_elo", "division_floor").Where("event_id = ?", tID).Scan(ctx); err != nil {
				return err
			}
			for _, ep := range existingParts {
				pIDStr := ep.PlayerID.String()
				existingPINs[pIDStr] = ep.Pin
				existingEloBeforeSingles[pIDStr] = ep.EloBeforeSingles
				existingEloBeforeDoubles[pIDStr] = ep.EloBeforeDoubles
				existingEloAfterSingles[pIDStr] = ep.EloAfterSingles
				existingEloAfterDoubles[pIDStr] = ep.EloAfterDoubles
				existingPlacement[pIDStr] = ep.Placement
				existingPlacementBonusElo[pIDStr] = ep.PlacementBonusElo
				existingDivisionFloor[pIDStr] = ep.DivisionFloor
			}
		}

		// Scrub existing groups, participants, and teams
		if _, err := tx.NewDelete().TableExpr("group_participants").Where("group_id IN (SELECT id FROM groups WHERE event_id = ?)", tID).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().TableExpr("groups").Where("event_id = ?", tID).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().TableExpr("event_participants").Where("event_id = ?", tID).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().TableExpr("team_players").Where("team_id IN (SELECT id FROM teams WHERE event_id = ?)", tID).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().TableExpr("teams").Where("event_id = ?", tID).Exec(ctx); err != nil {
			return err
		}

		// Refresh participants in bulk, preserving existing PINs and generating unique new ones
		if len(t.Participants) > 0 {
			// Seed the used-PIN set with all preserved existing PINs
			usedPINs := make(map[string]bool)
			for _, pin := range existingPINs {
				if pin != "" && pin != "0000" {
					usedPINs[pin] = true
				}
			}

			partModels := make([]EventParticipantModel, len(t.Participants))
			for i, p := range t.Participants {
				pID, err := uuid.Parse(p.ID)
				if err != nil {
					return err
				}
				code := existingPINs[p.ID]
				if code == "" || code == "0000" {
					code = pin.UniqueInBatch(usedPINs)
				}

				// Preserve existing Elo Before/After if present in DB; fallback
				// to the player's current Elo in whichever pool this event's
				// age category dictates (see player.Player.EloFor) -- a newly
				// added participant has no prior snapshot to preserve.
				fallbackSingles := p.EloFor(t.AgeCategory, "singles")
				fallbackDoubles := p.EloFor(t.AgeCategory, "doubles")
				eloBeforeS := &fallbackSingles
				if existingS, ok := existingEloBeforeSingles[p.ID]; ok && existingS != nil {
					eloBeforeS = existingS
				}
				eloBeforeD := &fallbackDoubles
				if existingD, ok := existingEloBeforeDoubles[p.ID]; ok && existingD != nil {
					eloBeforeD = existingD
				}

				divisionFloor, entered := existingDivisionFloor[p.ID]
				if !entered {
					divisionFloor = p.EntryDivisionFloor(t.AgeCategory)
				}

				partModels[i] = EventParticipantModel{
					DivisionFloor:     divisionFloor,
					EventID:           tID,
					PlayerID:          pID,
					Pin:               code,
					EloBeforeSingles:  eloBeforeS,
					EloBeforeDoubles:  eloBeforeD,
					EloAfterSingles:   existingEloAfterSingles[p.ID],
					EloAfterDoubles:   existingEloAfterDoubles[p.ID],
					Placement:         existingPlacement[p.ID],
					PlacementBonusElo: existingPlacementBonusElo[p.ID],
				}
			}
			if _, err = tx.NewInsert().Model(&partModels).Exec(ctx); err != nil {
				return err
			}
		}

		// Refresh teams and team players in bulk
		if len(t.Teams) > 0 {
			teamModels := make([]TeamModel, len(t.Teams))
			var tpModels []TeamPlayerModel
			for i, team := range t.Teams {
				teamID, err := uuid.Parse(team.ID)
				if err != nil {
					return err
				}
				teamModels[i] = TeamModel{
					ID:      teamID,
					EventID: tID,
					Name:    team.Name,
				}
				for _, p := range team.Players {
					pID, err := uuid.Parse(p.ID)
					if err != nil {
						return err
					}
					tpModels = append(tpModels, TeamPlayerModel{
						TeamID:   teamID,
						PlayerID: pID,
					})
				}
			}
			if _, err = tx.NewInsert().Model(&teamModels).Exec(ctx); err != nil {
				return err
			}
			if len(tpModels) > 0 {
				if _, err = tx.NewInsert().Model(&tpModels).Exec(ctx); err != nil {
					return err
				}
			}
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

		// Replace stage rules if changed
		if len(t.StageRules) > 0 {
			if err := replaceStageRules(ctx, tx, t.ID, t.StageRules); err != nil {
				return err
			}
		}

		return nil
	})
}

func (r *EventRepository) Delete(ctx context.Context, idStr string) error {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return err
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		// Manual cascade since SQLite FK cascade may not be enabled
		if _, err := tx.NewDelete().TableExpr("group_participants").Where("group_id IN (SELECT id FROM groups WHERE event_id = ?)", id).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().TableExpr("groups").Where("event_id = ?", id).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().TableExpr("event_participants").Where("event_id = ?", id).Exec(ctx); err != nil {
			return err
		}
		_, err = tx.NewDelete().Model(&EventModel{}).Where("id = ?", id).Exec(ctx)
		if err != nil {
			return err
		}
		return nil
	})
}

func (r *EventRepository) UpdateEventIDBulk(ctx context.Context, eventIDs []string, tournamentID string) error {
	if len(eventIDs) == 0 {
		return nil
	}

	var uuids []uuid.UUID
	for _, idStr := range eventIDs {
		if u, err := uuid.Parse(idStr); err == nil {
			uuids = append(uuids, u)
		}
	}
	if len(uuids) == 0 {
		return nil
	}

	tournamentUUID, err := uuid.Parse(tournamentID)
	if err != nil {
		return err
	}

	_, err = ExtractDB(ctx, r.db).NewUpdate().
		Model((*EventModel)(nil)).
		Set("tournament_id = ?", tournamentUUID).
		Where("id IN (?)", bun.List(uuids)).
		Exec(ctx)

	return err
}
