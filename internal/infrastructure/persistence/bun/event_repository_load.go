package bun

import (
	"context"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"github.com/google/uuid"
)

func (r *EventRepository) GetAll(ctx context.Context) ([]*event.Event, error) {
	var models []EventModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&models).Order("start_date DESC").Scan(ctx); err != nil {
		return nil, err
	}

	// Batch-load participant counts per event
	type countRow struct {
		EventID uuid.UUID `bun:"event_id"`
		Count   int       `bun:"count"`
	}
	var counts []countRow
	if err := ExtractDB(ctx, r.db).NewSelect().
		TableExpr("event_participants").
		ColumnExpr("event_id, COUNT(*) AS count").
		GroupExpr("event_id").
		Scan(ctx, &counts); err != nil {
		return nil, err
	}

	countMap := make(map[uuid.UUID]int, len(counts))
	for _, c := range counts {
		countMap[c.EventID] = c.Count
	}

	events := make([]*event.Event, len(models))
	for i, m := range models {
		// Build a placeholder Participants slice so len() returns the real count
		cnt := countMap[m.ID]
		participants := make([]*player.Player, cnt)
		for j := range participants {
			participants[j] = &player.Player{}
		}

		var tournamentIDPtr *string
		if m.TournamentID != nil {
			s := m.TournamentID.String()
			tournamentIDPtr = &s
		}

		events[i] = &event.Event{
			ID:     m.ID.String(),
			Name:   m.Name,
			Type:   m.Type,
			Format: m.Format,

			Status:                m.Status,
			EventCategory:         m.EventCategory,
			AgeCategory:           m.AgeCategory,
			StartDate:             m.StartDate,
			EndDate:               m.EndDate,
			GroupCount:            m.GroupCount,
			GroupPassCount:        m.GroupPassCount,
			LosersGroupPassCount:  m.LosersGroupPassCount,
			BestExtraQualifiers:   m.BestExtraQualifiers,
			KnockoutFillSize:      m.KnockoutFillSize,
			RegistrationOpen:      m.RegistrationOpen,
			TournamentID:          tournamentIDPtr,
			SkipElo:               m.SkipElo,
			WinnerName:            m.WinnerName,
			NumTables:             m.NumTables,
			HasThirdPlaceMatch:    m.HasThirdPlaceMatch,
			KnockoutBracketsCount: m.KnockoutBracketsCount,
			Metrics:               m.Metrics,
			ManualSeedingLocked:   m.ManualSeedingLocked,
			SkipDivisionSplit:     m.SkipDivisionSplit,
			UseGenderDivisions:    m.UseGenderDivisions,
			Participants:          participants,
		}
	}
	return events, nil
}

// GetByIDLite returns a event without eagerly loading the heavy Matches
// relation (which JOINs 4 player tables per match and then fetches all sets).
// Use this when you only need metadata, participants, teams, and rules.
func (r *EventRepository) GetByIDLite(ctx context.Context, idStr string) (*event.Event, error) {
	return r.getWithoutMatches(ctx, idStr, true)
}

// GetMeta returns only the event's own fields and stage rules: no
// participants, teams, groups or matches.
func (r *EventRepository) GetMeta(ctx context.Context, idStr string) (*event.Event, error) {
	return r.getWithoutMatches(ctx, idStr, false)
}

func (r *EventRepository) getWithoutMatches(ctx context.Context, idStr string, withRoster bool) (*event.Event, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return nil, err
	}

	model := new(EventModel)
	var participants []EventParticipantModel
	var teamModels []TeamModel
	var teamPlayerModels []TeamPlayerModel
	var stageRules []StageRuleModel
	db := ExtractDB(ctx, r.db)
	reads := []readFunc{
		func(ctx context.Context) error { return db.NewSelect().Model(model).Where("id = ?", id).Scan(ctx) },
		func(ctx context.Context) error {
			return db.NewSelect().Model(&stageRules).Where("event_id = ?", id).Scan(ctx)
		},
	}
	if withRoster {
		reads = append(reads, rosterReads(db, id, &participants, &teamModels, &teamPlayerModels)...)
	}
	if err := together(ctx, reads...); err != nil {
		return nil, err
	}
	attachTeamPlayers(teamModels, teamPlayerModels)
	model.Participants, model.Teams, model.StageRules = participants, teamModels, stageRules

	toPlayer := modelToPlayerOrEmpty

	var participantPlayers []*player.Player
	for _, pt := range model.Participants {
		if pt.Player != nil {
			p := toPlayer(pt.Player)
			p.ApplyEntryHold(pt.DivisionFloor)
			if pt.EloBeforeSingles != nil {
				p.SinglesElo = *pt.EloBeforeSingles
			}
			if pt.EloBeforeDoubles != nil {
				p.DoublesElo = *pt.EloBeforeDoubles
			}
			participantPlayers = append(participantPlayers, p)
		}
	}

	var teams []*event.Team
	for _, tm := range model.Teams {
		var teamPlayers []*player.Player
		for _, tp := range tm.TeamPlayers {
			if tp.Player != nil {
				teamPlayers = append(teamPlayers, toPlayer(tp.Player))
			}
		}
		teams = append(teams, &event.Team{
			ID:      tm.ID.String(),
			EventID: tm.EventID.String(),
			Name:    tm.Name,
			Players: teamPlayers,
		})
	}

	var tournamentIDPtr *string
	if model.TournamentID != nil {
		s := model.TournamentID.String()
		tournamentIDPtr = &s
	}

	sRules := make([]event.StageRule, len(model.StageRules))
	for i, srm := range model.StageRules {
		sRules[i] = stageRuleToDomain(srm)
	}

	return &event.Event{
		ID:     model.ID.String(),
		Name:   model.Name,
		Status: model.Status,
		Type:   model.Type,
		Format: model.Format,

		EventCategory:         model.EventCategory,
		AgeCategory:           model.AgeCategory,
		StartDate:             model.StartDate,
		EndDate:               model.EndDate,
		GroupCount:            model.GroupCount,
		GroupPassCount:        model.GroupPassCount,
		LosersGroupPassCount:  model.LosersGroupPassCount,
		BestExtraQualifiers:   model.BestExtraQualifiers,
		KnockoutFillSize:      model.KnockoutFillSize,
		RegistrationOpen:      model.RegistrationOpen,
		TournamentID:          tournamentIDPtr,
		SkipElo:               model.SkipElo,
		WinnerName:            model.WinnerName,
		Participants:          participantPlayers,
		Groups:                nil,
		Rules:                 []event.Rule{},
		StageRules:            sRules,
		Matches:               nil,
		Teams:                 teams,
		TeamFormat:            model.TeamFormat,
		NumTables:             model.NumTables,
		HasThirdPlaceMatch:    model.HasThirdPlaceMatch,
		KnockoutBracketsCount: model.KnockoutBracketsCount,
		Metrics:               model.Metrics,
		ManualSeedingLocked:   model.ManualSeedingLocked,
		SkipDivisionSplit:     model.SkipDivisionSplit,
		UseGenderDivisions:    model.UseGenderDivisions,
	}, nil
}

func (r *EventRepository) GetByID(ctx context.Context, idStr string) (*event.Event, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return nil, err
	}

	model := new(EventModel)
	var participants []EventParticipantModel
	var teamModels []TeamModel
	var teamPlayerModels []TeamPlayerModel
	var groupModels []GroupModel
	var groupParticipants []GroupParticipantModel
	var matchModels []MatchModel
	var sets []MatchSetModel
	var stageRules []StageRuleModel
	db := ExtractDB(ctx, r.db)
	groupIDs := db.NewSelect().Model((*GroupModel)(nil)).Column("id").Where("event_id = ?", id)
	matchIDs := db.NewSelect().Model((*MatchModel)(nil)).Column("id").Where("event_id = ?", id)
	reads := append(rosterReads(db, id, &participants, &teamModels, &teamPlayerModels),
		func(ctx context.Context) error { return db.NewSelect().Model(model).Where("id = ?", id).Scan(ctx) },
		func(ctx context.Context) error {
			return db.NewSelect().Model(&stageRules).Where("event_id = ?", id).Scan(ctx)
		},
		func(ctx context.Context) error {
			return db.NewSelect().Model(&groupModels).Where("event_id = ?", id).OrderExpr("name ASC").Scan(ctx)
		},
		func(ctx context.Context) error {
			return db.NewSelect().Model(&groupParticipants).Relation("Player").Where("group_participant_model.group_id IN (?)", groupIDs).OrderExpr("position ASC").Scan(ctx)
		},
		func(ctx context.Context) error {
			return db.NewSelect().Model(&matchModels).
				Relation("TeamAPlayer1").Relation("TeamAPlayer2").Relation("TeamBPlayer1").Relation("TeamBPlayer2").
				Where("?TableAlias.event_id = ?", id).Scan(ctx)
		},
		func(ctx context.Context) error {
			return db.NewSelect().Model(&sets).Where("match_id IN (?)", matchIDs).OrderExpr("set_number ASC").Scan(ctx)
		},
	)
	if err := together(ctx, reads...); err != nil {
		return nil, err
	}

	attachTeamPlayers(teamModels, teamPlayerModels)
	gpByGroup := make(map[uuid.UUID][]GroupParticipantModel, len(groupModels))
	for _, gp := range groupParticipants {
		gpByGroup[gp.GroupID] = append(gpByGroup[gp.GroupID], gp)
	}
	for i := range groupModels {
		groupModels[i].Participants = gpByGroup[groupModels[i].ID]
	}
	setsByMatch := make(map[string][]MatchSetModel, len(matchModels))
	for _, set := range sets {
		setsByMatch[set.MatchID] = append(setsByMatch[set.MatchID], set)
	}
	for i := range matchModels {
		matchModels[i].Sets = setsByMatch[matchModels[i].ID.String()]
	}
	model.Participants, model.Teams, model.Groups, model.Matches, model.StageRules = participants, teamModels, groupModels, matchModels, stageRules

	// Helper to convert PlayerModel to domain player
	toPlayer := modelToPlayerOrEmpty

	// ── 1. Assemble participants ────────────────────────────────────────────
	var participantPlayers []*player.Player
	// Also build a snapshot Elo lookup keyed by player UUID for use in groups/teams.
	snapshotSinglesElo := make(map[uuid.UUID]int16, len(model.Participants))
	snapshotDoublesElo := make(map[uuid.UUID]int16, len(model.Participants))
	for _, pt := range model.Participants {
		if pt.Player != nil {
			p := toPlayer(pt.Player)
			p.ApplyEntryHold(pt.DivisionFloor)
			if pt.EloBeforeSingles != nil {
				p.SinglesElo = *pt.EloBeforeSingles
				snapshotSinglesElo[pt.PlayerID] = *pt.EloBeforeSingles
			} else {
				snapshotSinglesElo[pt.PlayerID] = pt.Player.SinglesElo
			}
			if pt.EloBeforeDoubles != nil {
				p.DoublesElo = *pt.EloBeforeDoubles
				snapshotDoublesElo[pt.PlayerID] = *pt.EloBeforeDoubles
			} else {
				snapshotDoublesElo[pt.PlayerID] = pt.Player.DoublesElo
			}
			participantPlayers = append(participantPlayers, p)
		}
	}

	// ── 2. Assemble teams ───────────────────────────────────────────────────
	var teams []*event.Team
	teamMapDomain := make(map[uuid.UUID]*event.Team)
	for _, tm := range model.Teams {
		var teamPlayers []*player.Player
		for _, tp := range tm.TeamPlayers {
			if tp.Player != nil {
				teamPlayers = append(teamPlayers, toPlayer(tp.Player))
			}
		}
		t := &event.Team{
			ID:      tm.ID.String(),
			EventID: tm.EventID.String(),
			Name:    tm.Name,
			Players: teamPlayers,
		}
		teams = append(teams, t)
		teamMapDomain[tm.ID] = t
	}

	// ── 3. Assemble groups ──────────────────────────────────────────────────
	isTeamType := model.Type == "doubles" || model.Type == "mixed_doubles" || model.Type == "teams"

	var groups []event.Group
	for _, gm := range model.Groups {
		var groupPlayers []*player.Player
		for _, gp := range gm.Participants {
			if gp.Player != nil {
				p := toPlayer(gp.Player)
				// Use snapshot Elo for display consistency with division grouping.
				if snap, ok := snapshotSinglesElo[gp.PlayerID]; ok {
					p.SinglesElo = snap
				}
				if snap, ok := snapshotDoublesElo[gp.PlayerID]; ok {
					p.DoublesElo = snap
				}
				groupPlayers = append(groupPlayers, p)
			} else if isTeamType {
				// For doubles/teams, group participants use team IDs.
				// Avg Elo is computed from each team member's snapshot Elo.
				if tm, ok := teamMapDomain[gp.PlayerID]; ok {
					avgElo := int16(1000)
					tps := tm.Players
					if len(tps) > 0 {
						sum := int32(0)
						for _, tp := range tps {
							if model.Type == "doubles" || model.Type == "mixed_doubles" {
								if e, ok := snapshotDoublesElo[uuid.MustParse(tp.ID)]; ok {
									sum += int32(e)
								} else {
									sum += int32(tp.DoublesElo)
								}
							} else {
								if e, ok := snapshotSinglesElo[uuid.MustParse(tp.ID)]; ok {
									sum += int32(e)
								} else {
									sum += int32(tp.SinglesElo)
								}
							}
						}
						avgElo = int16(sum / int32(len(tps)))
					}
					groupPlayers = append(groupPlayers, &player.Player{
						ID:         tm.ID,
						FirstName:  tm.Name,
						LastName:   "",
						SinglesElo: avgElo,
						DoublesElo: avgElo,
					})
				}
			}
		}
		groups = append(groups, event.Group{
			ID:      gm.ID.String(),
			Name:    gm.Name,
			Players: groupPlayers,
		})
	}

	// ── 4. Assemble matches ─────────────────────────────────────────────────
	// For doubles/teams, build a reverse map: player ID → team ID
	playerToTeam := make(map[uuid.UUID]uuid.UUID)
	if isTeamType {
		for _, tm := range model.Teams {
			for _, tp := range tm.TeamPlayers {
				playerToTeam[tp.PlayerID] = tm.ID
			}
		}
	}

	var matches []event.Match
	for _, mm := range model.Matches {
		wt := ""
		if mm.WinnerTeam != nil {
			wt = *mm.WinnerTeam
		}

		var sets []event.MatchSet
		for _, sm := range mm.Sets {
			sets = append(sets, event.MatchSet{
				Number: sm.SetNumber,
				ScoreA: sm.ScoreA,
				ScoreB: sm.ScoreB,
			})
		}

		teamAID := mm.TeamAPlayer1ID
		teamBID := mm.TeamBPlayer1ID
		if isTeamType && mm.TeamMatchID == nil {
			if tid, ok := playerToTeam[mm.TeamAPlayer1ID]; ok {
				teamAID = tid
			}
			if tid, ok := playerToTeam[mm.TeamBPlayer1ID]; ok {
				teamBID = tid
			}
		}

		teamAPlayer := &player.Player{ID: teamAID.String()}
		teamBPlayer := &player.Player{ID: teamBID.String()}
		if isTeamType {
			if tm, ok := teamMapDomain[teamAID]; ok {
				teamAPlayer.FirstName = tm.Name
			} else if mm.TeamAPlayer1 != nil {
				teamAPlayer.FirstName = mm.TeamAPlayer1.FirstName
				teamAPlayer.LastName = mm.TeamAPlayer1.LastName
				teamAPlayer.SinglesElo = mm.TeamAPlayer1.SinglesElo
				teamAPlayer.DoublesElo = mm.TeamAPlayer1.DoublesElo
			}
			if tm, ok := teamMapDomain[teamBID]; ok {
				teamBPlayer.FirstName = tm.Name
			} else if mm.TeamBPlayer1 != nil {
				teamBPlayer.FirstName = mm.TeamBPlayer1.FirstName
				teamBPlayer.LastName = mm.TeamBPlayer1.LastName
				teamBPlayer.SinglesElo = mm.TeamBPlayer1.SinglesElo
				teamBPlayer.DoublesElo = mm.TeamBPlayer1.DoublesElo
			}
		} else {
			if mm.TeamAPlayer1 != nil {
				teamAPlayer.FirstName = mm.TeamAPlayer1.FirstName
				teamAPlayer.LastName = mm.TeamAPlayer1.LastName
				teamAPlayer.SinglesElo = mm.TeamAPlayer1.SinglesElo
				teamAPlayer.DoublesElo = mm.TeamAPlayer1.DoublesElo
			}
			if mm.TeamBPlayer1 != nil {
				teamBPlayer.FirstName = mm.TeamBPlayer1.FirstName
				teamBPlayer.LastName = mm.TeamBPlayer1.LastName
				teamBPlayer.SinglesElo = mm.TeamBPlayer1.SinglesElo
				teamBPlayer.DoublesElo = mm.TeamBPlayer1.DoublesElo
			}
		}

		var teamMatchIDPtr *string
		if mm.TeamMatchID != nil {
			s := mm.TeamMatchID.String()
			teamMatchIDPtr = &s
		}

		var refereeIDPtr *string
		if mm.RefereeID != nil {
			s := mm.RefereeID.String()
			refereeIDPtr = &s
		}

		m := event.Match{
			ID:          mm.ID.String(),
			EventID:     mm.EventID.String(),
			MatchType:   mm.MatchType,
			Status:      mm.Status,
			IsForfeit:   mm.IsForfeit,
			WinnerTeam:  wt,
			TeamA:       []*player.Player{teamAPlayer},
			TeamB:       []*player.Player{teamBPlayer},
			Sets:        sets,
			TeamMatchID: teamMatchIDPtr,
			Stage:       mm.Stage,
			DivisionID:  mm.DivisionID,
			UpdatedAt:   mm.UpdatedAt,
			RefereeID:   refereeIDPtr,
			TableNumber: mm.TableNumber,
			Pin:         mm.Pin,
			RoundNumber: mm.RoundNumber,
			EloDeltaA:   mm.EloDeltaA,
			EloDeltaB:   mm.EloDeltaB,
		}

		// Doubles rubbers of a team match carry both partners per side.
		if mm.TeamMatchID != nil {
			if p := partnerFromModel(mm.TeamAPlayer2); p != nil {
				m.TeamA = append(m.TeamA, p)
			}
			if p := partnerFromModel(mm.TeamBPlayer2); p != nil {
				m.TeamB = append(m.TeamB, p)
			}
		}

		// For parent team matches (MatchType=teams, no TeamMatchID), compute sub-match wins
		// and store them as a single virtual set so ScoreA()/ScoreB() reflect team scores correctly.
		if mm.MatchType == "teams" && mm.TeamMatchID == nil {
			subWinsA, subWinsB := 0, 0
			for _, other := range model.Matches {
				if other.TeamMatchID == nil || other.TeamMatchID.String() != mm.ID.String() {
					continue
				}
				if other.Status == "finished" && other.WinnerTeam != nil {
					if *other.WinnerTeam == "A" {
						subWinsA++
					} else if *other.WinnerTeam == "B" {
						subWinsB++
					}
				}
			}
			// Inject a virtual set that encodes sub-match wins so ScoreA/B work in templates
			m.Sets = []event.MatchSet{{Number: 1, ScoreA: subWinsA, ScoreB: subWinsB}}
		}
		matches = append(matches, m)
	}

	var tournamentIDPtr *string
	if model.TournamentID != nil {
		s := model.TournamentID.String()
		tournamentIDPtr = &s
	}

	sRules := make([]event.StageRule, len(model.StageRules))
	for i, srm := range model.StageRules {
		sRules[i] = stageRuleToDomain(srm)
	}

	return &event.Event{
		ID:     model.ID.String(),
		Name:   model.Name,
		Status: model.Status,
		Type:   model.Type,
		Format: model.Format,

		EventCategory:         model.EventCategory,
		AgeCategory:           model.AgeCategory,
		StartDate:             model.StartDate,
		EndDate:               model.EndDate,
		GroupCount:            model.GroupCount,
		GroupPassCount:        model.GroupPassCount,
		LosersGroupPassCount:  model.LosersGroupPassCount,
		BestExtraQualifiers:   model.BestExtraQualifiers,
		KnockoutFillSize:      model.KnockoutFillSize,
		RegistrationOpen:      model.RegistrationOpen,
		TournamentID:          tournamentIDPtr,
		SkipElo:               model.SkipElo,
		WinnerName:            model.WinnerName,
		Participants:          participantPlayers,
		Groups:                groups,
		Rules:                 []event.Rule{},
		StageRules:            sRules,
		Matches:               matches,
		Teams:                 teams,
		TeamFormat:            model.TeamFormat,
		NumTables:             model.NumTables,
		HasThirdPlaceMatch:    model.HasThirdPlaceMatch,
		KnockoutBracketsCount: model.KnockoutBracketsCount,
		Metrics:               model.Metrics,
		ManualSeedingLocked:   model.ManualSeedingLocked,
		SkipDivisionSplit:     model.SkipDivisionSplit,
		UseGenderDivisions:    model.UseGenderDivisions,
	}, nil
}

func (r *EventRepository) GetByTournamentID(ctx context.Context, tournamentID uuid.UUID, deep bool) ([]*event.Event, error) {
	var models []EventModel
	if err := ExtractDB(ctx, r.db).NewSelect().
		Model(&models).
		Relation("StageRules").
		Where("tournament_id = ?", tournamentID).
		Order("start_date DESC").
		Scan(ctx); err != nil {
		return nil, err
	}
	return r.hydrateEvents(ctx, models, deep)
}

// GetByParticipantID returns every event a player is registered in (as a
// direct participant), fully hydrated with matches for stats purposes. All
// relations are batch-loaded (see hydrateEvents) to avoid N+1 queries.
func (r *EventRepository) GetByParticipantID(ctx context.Context, playerID string) ([]*event.Event, error) {
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return nil, err
	}

	var models []EventModel
	if err := ExtractDB(ctx, r.db).NewSelect().
		Model(&models).
		Relation("StageRules").
		Where("id IN (SELECT event_id FROM event_participants WHERE player_id = ?)", pID).
		Order("start_date DESC").
		Scan(ctx); err != nil {
		return nil, err
	}
	return r.hydrateEvents(ctx, models, true)
}

func (r *EventRepository) GetTournamentNumTables(ctx context.Context, tournamentID string) (int, error) {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return 0, err
	}
	var tournamentModel TournamentModel
	err = ExtractDB(ctx, r.db).NewSelect().
		Model(&tournamentModel).
		Column("num_tables").
		Where("id = ?", tID).
		Scan(ctx)
	if err != nil {
		return 0, err
	}
	return tournamentModel.NumTables, nil
}
