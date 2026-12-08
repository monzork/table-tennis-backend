package bun

import (
	"context"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/domain/tournament"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

type TournamentRepository struct {
	db             *bun.DB
	tournamentRepo *EventRepository
}

func NewTournamentRepository(db *bun.DB, tournamentRepo *EventRepository) *TournamentRepository {
	return &TournamentRepository{
		db:             db,
		tournamentRepo: tournamentRepo,
	}
}

func (r *TournamentRepository) DB() *bun.DB { return r.db }

func (r *TournamentRepository) Save(ctx context.Context, e *tournament.Tournament) error {
	id, err := uuid.Parse(e.ID)
	if err != nil {
		return err
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {

		model := &TournamentModel{
			ID:                      id,
			Name:                    e.Name,
			DivisionIDs:             e.DivisionIDs,
			SkipElo:                 e.SkipElo,
			StartDate:               e.StartDate,
			EndDate:                 e.EndDate,
			NumTables:               e.NumTables,
			TablePriorities:         e.TablePriorities,
			FederationEndorsed:      e.FederationEndorsed,
			IncludeIDPhotosInReport: e.IncludeIDPhotosInReport,
		}

		_, err := tx.NewInsert().Model(model).Exec(ctx)
		if err != nil {
			return err
		}

		for _, t := range e.Events {
			if err := r.tournamentRepo.SaveTx(ctx, tx, t); err != nil {
				return err
			}
		}

		return nil
	})
}

func (r *TournamentRepository) GetByID(ctx context.Context, idStr string) (*tournament.Tournament, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return nil, err
	}

	model := new(TournamentModel)
	var tourneys []*event.Event
	if err := together(ctx,
		func(ctx context.Context) error {
			return ExtractDB(ctx, r.db).NewSelect().Model(model).Where("id = ?", id).Scan(ctx)
		},
		func(ctx context.Context) (err error) {
			tourneys, err = r.tournamentRepo.GetByTournamentID(ctx, id, false)
			return err
		},
	); err != nil {
		return nil, err
	}

	return &tournament.Tournament{
		ID:                      model.ID.String(),
		Name:                    model.Name,
		DivisionIDs:             model.DivisionIDs,
		SkipElo:                 model.SkipElo,
		StartDate:               model.StartDate,
		EndDate:                 model.EndDate,
		NumTables:               model.NumTables,
		TablePriorities:         model.TablePriorities,
		FederationEndorsed:      model.FederationEndorsed,
		IncludeIDPhotosInReport: model.IncludeIDPhotosInReport,
		Events:                  tourneys,
	}, nil
}

func (r *TournamentRepository) GetByIDDeep(ctx context.Context, idStr string) (*tournament.Tournament, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return nil, err
	}

	model := new(TournamentModel)
	var tourneys []*event.Event
	if err := together(ctx,
		func(ctx context.Context) error {
			return ExtractDB(ctx, r.db).NewSelect().Model(model).Where("id = ?", id).Scan(ctx)
		},
		func(ctx context.Context) (err error) {
			tourneys, err = r.tournamentRepo.GetByTournamentID(ctx, id, true)
			return err
		},
	); err != nil {
		return nil, err
	}

	return &tournament.Tournament{
		ID:                      model.ID.String(),
		Name:                    model.Name,
		DivisionIDs:             model.DivisionIDs,
		SkipElo:                 model.SkipElo,
		StartDate:               model.StartDate,
		EndDate:                 model.EndDate,
		NumTables:               model.NumTables,
		TablePriorities:         model.TablePriorities,
		FederationEndorsed:      model.FederationEndorsed,
		IncludeIDPhotosInReport: model.IncludeIDPhotosInReport,
		Events:                  tourneys,
	}, nil
}

// GetHeaders returns several tournaments without their events.
func (r *TournamentRepository) GetHeaders(ctx context.Context, ids []string) ([]*tournament.Tournament, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var models []TournamentModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&models).Where("id IN (?)", bun.List(ids)).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]*tournament.Tournament, len(models))
	for i, m := range models {
		out[i] = &tournament.Tournament{ID: m.ID.String(), Name: m.Name, StartDate: m.StartDate, EndDate: m.EndDate}
	}
	return out, nil
}

func (r *TournamentRepository) GetAll(ctx context.Context) ([]*tournament.Tournament, error) {
	var models []TournamentModel
	var allEventModels []EventModel
	var allPartModels []EventParticipantModel
	var allTeamModels []TeamModel
	var allTPModels []TeamPlayerModel
	var allPlayers []PlayerModel
	db := ExtractDB(ctx, r.db)
	childEvents := db.NewSelect().Model((*EventModel)(nil)).Column("id").Where("tournament_id IS NOT NULL")
	childTeams := db.NewSelect().Model((*TeamModel)(nil)).Column("id").Where("event_id IN (?)", childEvents)
	entered := db.NewSelect().Model((*EventParticipantModel)(nil)).Column("player_id").Where("event_id IN (?)", childEvents)
	inTeams := db.NewSelect().Model((*TeamPlayerModel)(nil)).Column("player_id").Where("team_id IN (?)", childTeams)
	if err := together(ctx,
		func(ctx context.Context) error {
			return db.NewSelect().Model(&models).Order("created_at DESC").Scan(ctx)
		},
		func(ctx context.Context) error {
			return db.NewSelect().Model(&allEventModels).Where("tournament_id IS NOT NULL").Scan(ctx)
		},
		func(ctx context.Context) error {
			return db.NewSelect().Model(&allPartModels).Where("event_id IN (?)", childEvents).Scan(ctx)
		},
		func(ctx context.Context) error {
			return db.NewSelect().Model(&allTeamModels).Where("event_id IN (?)", childEvents).Order("name ASC").Scan(ctx)
		},
		func(ctx context.Context) error {
			return db.NewSelect().Model(&allTPModels).Where("team_id IN (?)", childTeams).Scan(ctx)
		},
		func(ctx context.Context) error {
			return db.NewSelect().Model(&allPlayers).Where("id IN (?) OR id IN (?)", entered, inTeams).Scan(ctx)
		},
	); err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, nil
	}

	playerCache := make(map[uuid.UUID]*PlayerModel, len(allPlayers))
	for i := range allPlayers {
		playerCache[allPlayers[i].ID] = &allPlayers[i]
	}

	toPlayer := modelToPlayer

	// Index everything
	partsByTournament := make(map[uuid.UUID][]EventParticipantModel)
	for _, pt := range allPartModels {
		partsByTournament[pt.EventID] = append(partsByTournament[pt.EventID], pt)
	}
	teamsByTournament := make(map[uuid.UUID][]TeamModel)
	for _, tm := range allTeamModels {
		teamsByTournament[tm.EventID] = append(teamsByTournament[tm.EventID], tm)
	}
	tpByTeam := make(map[uuid.UUID][]TeamPlayerModel)
	for _, tp := range allTPModels {
		tpByTeam[tp.TeamID] = append(tpByTeam[tp.TeamID], tp)
	}

	// Build events indexed by tournament
	tournamentsByEvent := make(map[string][]*event.Event)
	for _, m := range allEventModels {
		var participantPlayers []*player.Player
		for _, pt := range partsByTournament[m.ID] {
			if pm, ok := playerCache[pt.PlayerID]; ok {
				participantPlayers = append(participantPlayers, toPlayer(pm))
			}
		}

		var teams []*event.Team
		for _, tm := range teamsByTournament[m.ID] {
			var teamPlayers []*player.Player
			for _, tp := range tpByTeam[tm.ID] {
				if pm, ok := playerCache[tp.PlayerID]; ok {
					teamPlayers = append(teamPlayers, toPlayer(pm))
				}
			}
			teams = append(teams, &event.Team{
				ID:      tm.ID.String(),
				EventID: tm.EventID.String(),
				Name:    tm.Name,
				Players: teamPlayers,
			})
		}

		eidStr := ""
		if m.TournamentID != nil {
			eidStr = m.TournamentID.String()
		}

		var tournamentIDPtr *string
		if m.TournamentID != nil {
			s := m.TournamentID.String()
			tournamentIDPtr = &s
		}

		tournamentsByEvent[eidStr] = append(tournamentsByEvent[eidStr], &event.Event{
			ID:                  m.ID.String(),
			Name:                m.Name,
			Type:                m.Type,
			Format:              m.Format,
			Status:              m.Status,
			EventCategory:       m.EventCategory,
			StartDate:           m.StartDate,
			EndDate:             m.EndDate,
			GroupCount:          m.GroupCount,
			GroupPassCount:      m.GroupPassCount,
			BestExtraQualifiers: m.BestExtraQualifiers,
			KnockoutFillSize:    m.KnockoutFillSize,
			RegistrationOpen:    m.RegistrationOpen,
			TournamentID:        tournamentIDPtr,
			SkipElo:             m.SkipElo,
			Participants:        participantPlayers,
			Rules:               []event.Rule{},
			Matches:             []event.Match{},
			Teams:               teams,
			TeamFormat:          m.TeamFormat,
			Metrics:             m.Metrics,
			SkipDivisionSplit:   m.SkipDivisionSplit,
			UseGenderDivisions:  m.UseGenderDivisions,
		})
	}

	tournaments := make([]*tournament.Tournament, len(models))
	for i, m := range models {
		tournaments[i] = &tournament.Tournament{
			ID:                      m.ID.String(),
			Name:                    m.Name,
			DivisionIDs:             m.DivisionIDs,
			SkipElo:                 m.SkipElo,
			StartDate:               m.StartDate,
			EndDate:                 m.EndDate,
			NumTables:               m.NumTables,
			TablePriorities:         m.TablePriorities,
			FederationEndorsed:      m.FederationEndorsed,
			IncludeIDPhotosInReport: m.IncludeIDPhotosInReport,
			Events:                  tournamentsByEvent[m.ID.String()],
		}
	}
	return tournaments, nil
}

func (r *TournamentRepository) Update(ctx context.Context, e *tournament.Tournament) error {
	id, err := uuid.Parse(e.ID)
	if err != nil {
		return err
	}
	model := &TournamentModel{
		ID:                      id,
		Name:                    e.Name,
		DivisionIDs:             e.DivisionIDs,
		SkipElo:                 e.SkipElo,
		StartDate:               e.StartDate,
		EndDate:                 e.EndDate,
		NumTables:               e.NumTables,
		TablePriorities:         e.TablePriorities,
		FederationEndorsed:      e.FederationEndorsed,
		IncludeIDPhotosInReport: e.IncludeIDPhotosInReport,
	}
	_, err = ExtractDB(ctx, r.db).NewUpdate().Model(model).WherePK().Column("name", "division_ids", "skip_elo", "start_date", "end_date", "num_tables", "table_priorities", "federation_endorsed", "include_id_photos_in_report").Exec(ctx)
	return err
}

func (r *TournamentRepository) Delete(ctx context.Context, idStr string) error {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return err
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {

		// Find all events belonging to this tournament
		var tournamentIDs []uuid.UUID
		err := tx.NewSelect().
			Model((*EventModel)(nil)).
			Column("id").
			Where("tournament_id = ?", id).
			Scan(ctx, &tournamentIDs)
		if err != nil {
			return err
		}

		// Cascade-delete all event dependents in batch
		if len(tournamentIDs) > 0 {
			if _, err := tx.NewDelete().TableExpr("match_sets").Where("match_id IN (SELECT id FROM matches WHERE event_id IN (?))", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			// Clear self-referencing FKs before deleting matches
			if _, err := tx.NewUpdate().TableExpr("matches").Set("next_match_id = NULL, team_match_id = NULL").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("matches").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("event_stage_rules").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("group_participants").Where("group_id IN (SELECT id FROM groups WHERE event_id IN (?))", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("groups").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("event_participants").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("team_players").Where("team_id IN (SELECT id FROM teams WHERE event_id IN (?))", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("teams").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
		}

		// Delete the events themselves
		if len(tournamentIDs) > 0 {
			if _, err := tx.NewDelete().Model((*EventModel)(nil)).Where("tournament_id = ?", id).Exec(ctx); err != nil {
				return err
			}
		}

		// Delete the tournament
		if _, err := tx.NewDelete().Model(&TournamentModel{}).Where("id = ?", id).Exec(ctx); err != nil {
			return err
		}

		return nil
	})
}

func (r *TournamentRepository) DeleteEvents(ctx context.Context, idStrs []string) error {
	if len(idStrs) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(idStrs))
	for _, s := range idStrs {
		if uid, err := uuid.Parse(s); err == nil {
			ids = append(ids, uid)
		}
	}
	if len(ids) == 0 {
		return nil
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {

		var tournamentIDs []uuid.UUID
		err := tx.NewSelect().
			Model((*EventModel)(nil)).
			Column("id").
			Where("tournament_id IN (?)", bun.List(ids)).
			Scan(ctx, &tournamentIDs)
		if err != nil {
			return err
		}

		if len(tournamentIDs) > 0 {
			if _, err := tx.NewDelete().TableExpr("match_sets").Where("match_id IN (SELECT id FROM matches WHERE event_id IN (?))", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewUpdate().TableExpr("matches").Set("next_match_id = NULL, team_match_id = NULL").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("matches").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("event_stage_rules").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("group_participants").Where("group_id IN (SELECT id FROM groups WHERE event_id IN (?))", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("groups").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("event_participants").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("team_players").Where("team_id IN (SELECT id FROM teams WHERE event_id IN (?))", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().TableExpr("teams").Where("event_id IN (?)", bun.List(tournamentIDs)).Exec(ctx); err != nil {
				return err
			}
		}

		if len(tournamentIDs) > 0 {
			if _, err := tx.NewDelete().Model((*EventModel)(nil)).Where("tournament_id IN (?)", bun.List(ids)).Exec(ctx); err != nil {
				return err
			}
		}

		if _, err := tx.NewDelete().Model(&TournamentModel{}).Where("id IN (?)", bun.List(ids)).Exec(ctx); err != nil {
			return err
		}

		return nil
	})
}
