package bun

import (
	"context"
	cryptorand "crypto/rand"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"golang.org/x/sync/errgroup"
)

type EventRepository struct {
	db *bun.DB
}

func NewEventRepository(db *bun.DB) *EventRepository {
	return &EventRepository{db: db}
}

func (r *EventRepository) DB() *bun.DB { return r.db }

// generateUniqueTournamentPIN generates a 4-digit PIN (1000-9999) using crypto/rand,
// not already in usedPINs, then adds it to the set to prevent future collisions.
func generateUniqueTournamentPIN(usedPINs map[string]bool) string {
	var b [4]byte
	for {
		_, _ = cryptorand.Read(b[:])
		pinVal := int(binary.BigEndian.Uint32(b[:]))%9000 + 1000
		pin := fmt.Sprintf("%04d", pinVal)
		if !usedPINs[pin] {
			usedPINs[pin] = true
			return pin
		}
	}
}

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
	tID, err := uuid.Parse(t.ID)
	if err != nil {
		return err
	}

	var tournamentIDPtr *uuid.UUID
	if t.TournamentID != nil {
		uid, err := uuid.Parse(*t.TournamentID)
		if err != nil {
			return err
		}
		tournamentIDPtr = &uid
	}

	model := &EventModel{
		ID:     tID,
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
		TournamentID:          tournamentIDPtr,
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
	}
	if _, err := tx.NewInsert().Model(model).Exec(ctx); err != nil {
		return err
	}

	// Save participants in bulk with unique PINs per event. EloBefore is
	// seeded from whichever Elo pool this event's age category dictates
	// (see player.Player.EloFor) -- not always the Open rating -- since
	// FinishTournamentUseCase falls back to this snapshot as the frozen
	// start-of-event rating when computing match deltas.
	if len(t.Participants) > 0 {
		usedPINs := make(map[string]bool)
		partModels := make([]EventParticipantModel, len(t.Participants))
		for i, p := range t.Participants {
			pID, err := uuid.Parse(p.ID)
			if err != nil {
				return err
			}
			eloBeforeSingles := p.EloFor(t.AgeCategory, "singles")
			eloBeforeDoubles := p.EloFor(t.AgeCategory, "doubles")
			partModels[i] = EventParticipantModel{
				EventID:          tID,
				PlayerID:         pID,
				Pin:              generateUniqueTournamentPIN(usedPINs),
				EloBeforeSingles: &eloBeforeSingles,
				EloBeforeDoubles: &eloBeforeDoubles,
				DivisionFloor:    p.EntryDivisionFloor(t.AgeCategory),
			}
		}
		if _, err := tx.NewInsert().Model(&partModels).Exec(ctx); err != nil {
			return err
		}
	}

	// Save groups and group participants in bulk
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
			for _, p := range g.Players {
				pID, err := uuid.Parse(p.ID)
				if err != nil {
					return err
				}
				gpModels = append(gpModels, GroupParticipantModel{
					GroupID:  gID,
					PlayerID: pID,
				})
			}
		}
		if _, err := tx.NewInsert().Model(&groupModels).Exec(ctx); err != nil {
			return err
		}
		if len(gpModels) > 0 {
			if _, err := tx.NewInsert().Model(&gpModels).Exec(ctx); err != nil {
				return err
			}
		}
	}

	// Save default stage rules
	if err := saveStageRules(ctx, tx, t.StageRules); err != nil {
		return err
	}

	// Save teams and team players in bulk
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
		if _, err := tx.NewInsert().Model(&teamModels).Exec(ctx); err != nil {
			return err
		}
		if len(tpModels) > 0 {
			if _, err := tx.NewInsert().Model(&tpModels).Exec(ctx); err != nil {
				return err
			}
		}
	}

	return nil
}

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
	query := ExtractDB(ctx, r.db).NewSelect().
		Model(model).
		Relation("StageRules").
		Where("id = ?", id)
	if withRoster {
		query = query.
			Relation("Participants", func(q *bun.SelectQuery) *bun.SelectQuery {
				return q.Relation("Player")
			}).
			Relation("Teams", func(q *bun.SelectQuery) *bun.SelectQuery {
				return q.OrderExpr("name ASC")
			})
	}
	err = query.Scan(ctx)

	if err != nil {
		return nil, err
	}

	db := ExtractDB(ctx, r.db)

	// Fetch Team Players
	if len(model.Teams) > 0 {
		var teamIDs []uuid.UUID
		teamMap := make(map[uuid.UUID]*TeamModel)
		for i := range model.Teams {
			teamIDs = append(teamIDs, model.Teams[i].ID)
			teamMap[model.Teams[i].ID] = &model.Teams[i]
		}
		var tps []TeamPlayerModel
		if err := db.NewSelect().Model(&tps).Where("team_id IN (?)", bun.List(teamIDs)).Relation("Player").Scan(ctx); err != nil {
			return nil, err
		}
		for _, tp := range tps {
			if t, ok := teamMap[tp.TeamID]; ok {
				t.TeamPlayers = append(t.TeamPlayers, tp)
			}
		}
	}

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
	err = ExtractDB(ctx, r.db).NewSelect().
		Model(model).
		Relation("Participants", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.Relation("Player")
		}).
		Relation("Groups", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.OrderExpr("name ASC")
		}).
		Relation("Teams", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.OrderExpr("name ASC")
		}).
		Relation("Matches", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.Relation("TeamAPlayer1").
				Relation("TeamAPlayer2").
				Relation("TeamBPlayer1").
				Relation("TeamBPlayer2")
		}).
		Relation("StageRules").
		Where("id = ?", id).
		Scan(ctx)

	if err != nil {
		return nil, err
	}

	db := ExtractDB(ctx, r.db)

	// --- Workaround for Bun nested has-many panics: Manually fetch nested has-many relations ---

	// 1. Fetch Group Participants
	if len(model.Groups) > 0 {
		var groupIDs []uuid.UUID
		groupMap := make(map[uuid.UUID]*GroupModel)
		for i := range model.Groups {
			groupIDs = append(groupIDs, model.Groups[i].ID)
			groupMap[model.Groups[i].ID] = &model.Groups[i]
		}
		var gps []GroupParticipantModel
		if err := db.NewSelect().Model(&gps).Where("group_id IN (?)", bun.List(groupIDs)).Relation("Player").OrderExpr("position ASC").Scan(ctx); err != nil {
			return nil, err
		}
		for _, gp := range gps {
			if g, ok := groupMap[gp.GroupID]; ok {
				g.Participants = append(g.Participants, gp)
			}
		}
	}

	// 2. Fetch Team Players
	if len(model.Teams) > 0 {
		var teamIDs []uuid.UUID
		teamMap := make(map[uuid.UUID]*TeamModel)
		for i := range model.Teams {
			teamIDs = append(teamIDs, model.Teams[i].ID)
			teamMap[model.Teams[i].ID] = &model.Teams[i]
		}
		var tps []TeamPlayerModel
		if err := db.NewSelect().Model(&tps).Where("team_id IN (?)", bun.List(teamIDs)).Relation("Player").Scan(ctx); err != nil {
			return nil, err
		}
		for _, tp := range tps {
			if t, ok := teamMap[tp.TeamID]; ok {
				t.TeamPlayers = append(t.TeamPlayers, tp)
			}
		}
	}

	// 3. Fetch Match Sets
	if len(model.Matches) > 0 {
		var matchIDs []uuid.UUID
		matchMap := make(map[uuid.UUID]*MatchModel)
		for i := range model.Matches {
			matchIDs = append(matchIDs, model.Matches[i].ID)
			matchMap[model.Matches[i].ID] = &model.Matches[i]
		}
		var sets []MatchSetModel
		if err := db.NewSelect().Model(&sets).Where("match_id IN (?)", bun.List(matchIDs)).OrderExpr("set_number ASC").Scan(ctx); err != nil {
			return nil, err
		}
		for _, set := range sets {
			mID, _ := uuid.Parse(set.MatchID)
			if m, ok := matchMap[mID]; ok {
				m.Sets = append(m.Sets, set)
			}
		}
	}
	// -----------------------------------------------------------------------------------------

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

func (r *EventRepository) Update(ctx context.Context, t *event.Event) error {
	tID, err := uuid.Parse(t.ID)
	if err != nil {
		return err
	}

	var tournamentIDPtr *uuid.UUID
	if t.TournamentID != nil {
		uid, err := uuid.Parse(*t.TournamentID)
		if err != nil {
			return err
		}
		tournamentIDPtr = &uid
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {

		model := &EventModel{
			ID:     tID,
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
			TournamentID:          tournamentIDPtr,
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
		}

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
				pin := existingPINs[p.ID]
				if pin == "" || pin == "0000" {
					pin = generateUniqueTournamentPIN(usedPINs)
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
					Pin:               pin,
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

// hydrateEvents batch-loads all relations (participants, teams, groups,
// matches, sets) for the given event base models in a small, fixed number
// of parallel queries, regardless of how many events are being loaded.
func (r *EventRepository) hydrateEvents(ctx context.Context, models []EventModel, deep bool) ([]*event.Event, error) {
	if len(models) == 0 {
		return nil, nil
	}

	// Collect all event IDs
	tournamentIDs := make([]uuid.UUID, len(models))
	for i, m := range models {
		tournamentIDs[i] = m.ID
	}

	// Use errgroup for concurrent loading
	eg, egCtx := errgroup.WithContext(ctx)

	var allPartModels []EventParticipantModel
	var allTeamModels []TeamModel
	var allTPModels []TeamPlayerModel

	var allGroupModels []GroupModel
	var allGPModels []GroupParticipantModel

	var matchModels []MatchModel
	var allSetModels []MatchSetModel

	eg.Go(func() error {
		return ExtractDB(ctx, r.db).NewSelect().Model(&allPartModels).Where("event_id IN (?)", bun.List(tournamentIDs)).Scan(egCtx)
	})

	eg.Go(func() error {
		err := ExtractDB(ctx, r.db).NewSelect().Model(&allTeamModels).Where("event_id IN (?)", bun.List(tournamentIDs)).Order("name ASC").Scan(egCtx)
		if err != nil {
			return err
		}
		if len(allTeamModels) > 0 {
			teamIDs := make([]uuid.UUID, len(allTeamModels))
			for i, tm := range allTeamModels {
				teamIDs[i] = tm.ID
			}
			return ExtractDB(ctx, r.db).NewSelect().Model(&allTPModels).Where("team_id IN (?)", bun.List(teamIDs)).Scan(egCtx)
		}
		return nil
	})

	eg.Go(func() error {
		err := ExtractDB(ctx, r.db).NewSelect().Model(&allGroupModels).Where("event_id IN (?)", bun.List(tournamentIDs)).Order("name ASC").Scan(egCtx)
		if err != nil {
			return err
		}
		if len(allGroupModels) > 0 {
			groupIDs := make([]uuid.UUID, len(allGroupModels))
			for i, gm := range allGroupModels {
				groupIDs[i] = gm.ID
			}
			return ExtractDB(ctx, r.db).NewSelect().Model(&allGPModels).Where("group_id IN (?)", bun.List(groupIDs)).Relation("Player").OrderExpr("position ASC").Scan(egCtx)
		}
		return nil
	})

	if deep {
		eg.Go(func() error {
			if len(tournamentIDs) > 0 {
				if err := ExtractDB(ctx, r.db).NewSelect().Model(&matchModels).Where("event_id IN (?)", bun.List(tournamentIDs)).Scan(egCtx); err != nil {
					return err
				}
				matchIDs := make([]uuid.UUID, len(matchModels))
				for i, mm := range matchModels {
					matchIDs[i] = mm.ID
				}
				if len(matchIDs) > 0 {
					return ExtractDB(ctx, r.db).NewSelect().Model(&allSetModels).Where("match_id IN (?)", bun.List(matchIDs)).Order("match_id", "set_number ASC").Scan(egCtx)
				}
			}
			return nil
		})
	}

	if err := eg.Wait(); err != nil {
		return nil, err
	}

	// Collect all player IDs needed
	playerIDSet := make(map[uuid.UUID]bool)
	for _, pt := range allPartModels {
		playerIDSet[pt.PlayerID] = true
	}
	for _, tp := range allTPModels {
		playerIDSet[tp.PlayerID] = true
	}

	// Batch-load all players
	playerIDs := make([]uuid.UUID, 0, len(playerIDSet))
	for pid := range playerIDSet {
		playerIDs = append(playerIDs, pid)
	}
	playerCache := make(map[uuid.UUID]*PlayerModel)
	if len(playerIDs) > 0 {
		var allPlayers []PlayerModel
		if err := ExtractDB(ctx, r.db).NewSelect().Model(&allPlayers).Where("id IN (?)", bun.List(playerIDs)).Scan(ctx); err != nil {
			return nil, err
		}
		for i := range allPlayers {
			playerCache[allPlayers[i].ID] = &allPlayers[i]
		}
	}

	toPlayer := modelToPlayer

	// Index participants by event
	partsByTournament := make(map[uuid.UUID][]EventParticipantModel)
	for _, pt := range allPartModels {
		partsByTournament[pt.EventID] = append(partsByTournament[pt.EventID], pt)
	}

	// Index teams by event and team players by team
	teamsByTournament := make(map[uuid.UUID][]TeamModel)
	for _, tm := range allTeamModels {
		teamsByTournament[tm.EventID] = append(teamsByTournament[tm.EventID], tm)
	}
	tpByTeam := make(map[uuid.UUID][]TeamPlayerModel)
	for _, tp := range allTPModels {
		tpByTeam[tp.TeamID] = append(tpByTeam[tp.TeamID], tp)
	}

	// For doubles/teams, build a reverse map per event: player ID → team ID.
	// It must be keyed by event: the same player is often on a team in
	// several events of one tournament (e.g. Women's Doubles and Mixed
	// Teams), and a single tournament-wide map let the last event loaded
	// win -- tagging the player's matches with another event's team, so the
	// board couldn't match them and kept showing played pairings as pending.
	playerToTeam := make(map[uuid.UUID]map[uuid.UUID]uuid.UUID)
	teamMap := make(map[uuid.UUID]*TeamModel)
	for _, tm := range allTeamModels {
		tmCopy := tm
		teamMap[tm.ID] = &tmCopy
		if playerToTeam[tm.EventID] == nil {
			playerToTeam[tm.EventID] = make(map[uuid.UUID]uuid.UUID)
		}
		for _, tp := range tpByTeam[tm.ID] {
			playerToTeam[tm.EventID][tp.PlayerID] = tm.ID
		}
	}

	matchesByTournament := make(map[uuid.UUID][]event.Match)
	if deep {
		setsByMatch := make(map[string][]MatchSetModel)
		for _, sm := range allSetModels {
			setsByMatch[sm.MatchID] = append(setsByMatch[sm.MatchID], sm)
		}

		for _, mm := range matchModels {
			wt := ""
			if mm.WinnerTeam != nil {
				wt = *mm.WinnerTeam
			}

			var sets []event.MatchSet
			for _, sm := range setsByMatch[mm.ID.String()] {
				sets = append(sets, event.MatchSet{
					Number: sm.SetNumber,
					ScoreA: sm.ScoreA,
					ScoreB: sm.ScoreB,
				})
			}

			teamAID := mm.TeamAPlayer1ID
			teamBID := mm.TeamBPlayer1ID
			// In tournaments, some events might be team type and some singles
			var tType string
			for _, tm := range models {
				if tm.ID == mm.EventID {
					tType = tm.Type
					break
				}
			}
			isTeamType := tType == "doubles" || tType == "mixed_doubles" || tType == "teams"

			if isTeamType && mm.TeamMatchID == nil {
				if tid, ok := playerToTeam[mm.EventID][mm.TeamAPlayer1ID]; ok {
					teamAID = tid
				}
				if tid, ok := playerToTeam[mm.EventID][mm.TeamBPlayer1ID]; ok {
					teamBID = tid
				}
			}

			teamAPlayer := &player.Player{ID: teamAID.String()}
			teamBPlayer := &player.Player{ID: teamBID.String()}
			if isTeamType {
				if tm, ok := teamMap[teamAID]; ok {
					teamAPlayer.FirstName = tm.Name
				} else if pm, ok := playerCache[teamAID]; ok {
					teamAPlayer.FirstName = pm.FirstName
					teamAPlayer.LastName = pm.LastName
					teamAPlayer.SinglesElo = pm.SinglesElo
					teamAPlayer.DoublesElo = pm.DoublesElo
				}
				if tm, ok := teamMap[teamBID]; ok {
					teamBPlayer.FirstName = tm.Name
				} else if pm, ok := playerCache[teamBID]; ok {
					teamBPlayer.FirstName = pm.FirstName
					teamBPlayer.LastName = pm.LastName
					teamBPlayer.SinglesElo = pm.SinglesElo
					teamBPlayer.DoublesElo = pm.DoublesElo
				}
			} else {
				if pm, ok := playerCache[teamAID]; ok {
					teamAPlayer.FirstName = pm.FirstName
					teamAPlayer.LastName = pm.LastName
					teamAPlayer.SinglesElo = pm.SinglesElo
					teamAPlayer.DoublesElo = pm.DoublesElo
				}
				if pm, ok := playerCache[teamBID]; ok {
					teamBPlayer.FirstName = pm.FirstName
					teamBPlayer.LastName = pm.LastName
					teamBPlayer.SinglesElo = pm.SinglesElo
					teamBPlayer.DoublesElo = pm.DoublesElo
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
				if mm.TeamAPlayer2ID != nil {
					if p := partnerFromModel(playerCache[*mm.TeamAPlayer2ID]); p != nil {
						m.TeamA = append(m.TeamA, p)
					}
				}
				if mm.TeamBPlayer2ID != nil {
					if p := partnerFromModel(playerCache[*mm.TeamBPlayer2ID]); p != nil {
						m.TeamB = append(m.TeamB, p)
					}
				}
			}

			// Virtual set for parent team matches
			if mm.MatchType == "teams" && mm.TeamMatchID == nil {
				subWinsA, subWinsB := 0, 0
				for _, other := range matchModels {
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
				m.Sets = []event.MatchSet{{Number: 1, ScoreA: subWinsA, ScoreB: subWinsB}}
			}
			matchesByTournament[mm.EventID] = append(matchesByTournament[mm.EventID], m)
		}
	}

	// Index groups by event and group participants by group
	groupsByTournament := make(map[uuid.UUID][]GroupModel)
	for _, gm := range allGroupModels {
		groupsByTournament[gm.EventID] = append(groupsByTournament[gm.EventID], gm)
	}
	gpByGroup := make(map[uuid.UUID][]GroupParticipantModel)
	for _, gp := range allGPModels {
		gpByGroup[gp.GroupID] = append(gpByGroup[gp.GroupID], gp)
	}

	snapshotSinglesElo := make(map[uuid.UUID]map[uuid.UUID]int16)
	snapshotDoublesElo := make(map[uuid.UUID]map[uuid.UUID]int16)
	for _, pt := range allPartModels {
		if _, ok := snapshotSinglesElo[pt.EventID]; !ok {
			snapshotSinglesElo[pt.EventID] = make(map[uuid.UUID]int16)
			snapshotDoublesElo[pt.EventID] = make(map[uuid.UUID]int16)
		}
		if pt.EloBeforeSingles != nil {
			snapshotSinglesElo[pt.EventID][pt.PlayerID] = *pt.EloBeforeSingles
		} else if pm, ok := playerCache[pt.PlayerID]; ok {
			snapshotSinglesElo[pt.EventID][pt.PlayerID] = pm.SinglesElo
		}
		if pt.EloBeforeDoubles != nil {
			snapshotDoublesElo[pt.EventID][pt.PlayerID] = *pt.EloBeforeDoubles
		} else if pm, ok := playerCache[pt.PlayerID]; ok {
			snapshotDoublesElo[pt.EventID][pt.PlayerID] = pm.DoublesElo
		}
	}

	// Assemble events
	events := make([]*event.Event, len(models))
	for i, m := range models {
		var participantPlayers []*player.Player
		for _, pt := range partsByTournament[m.ID] {
			if pm, ok := playerCache[pt.PlayerID]; ok {
				p := toPlayer(pm)
				p.ApplyEntryHold(pt.DivisionFloor)
				if snapMap, ok := snapshotSinglesElo[m.ID]; ok {
					if snap, ok := snapMap[pt.PlayerID]; ok {
						p.SinglesElo = snap
					}
				}
				if snapMap, ok := snapshotDoublesElo[m.ID]; ok {
					if snap, ok := snapMap[pt.PlayerID]; ok {
						p.DoublesElo = snap
					}
				}
				participantPlayers = append(participantPlayers, p)
			}
		}

		var teams []*event.Team
		for _, tm := range teamsByTournament[m.ID] {
			var teamPlayers []*player.Player
			for _, tp := range tpByTeam[tm.ID] {
				if pm, ok := playerCache[tp.PlayerID]; ok {
					p := toPlayer(pm)
					if snapMap, ok := snapshotSinglesElo[m.ID]; ok {
						if snap, ok := snapMap[tp.PlayerID]; ok {
							p.SinglesElo = snap
						}
					}
					if snapMap, ok := snapshotDoublesElo[m.ID]; ok {
						if snap, ok := snapMap[tp.PlayerID]; ok {
							p.DoublesElo = snap
						}
					}
					teamPlayers = append(teamPlayers, p)
				}
			}
			teams = append(teams, &event.Team{
				ID:      tm.ID.String(),
				EventID: tm.EventID.String(),
				Name:    tm.Name,
				Players: teamPlayers,
			})
		}

		// Index teams by ID for doubles/teams group participants
		teamMapDomain := make(map[uuid.UUID]*event.Team)
		for _, tm := range teams {
			uid, _ := uuid.Parse(tm.ID)
			teamMapDomain[uid] = tm
		}

		var groups []event.Group
		isTeamType := m.Type == "doubles" || m.Type == "mixed_doubles" || m.Type == "teams"
		for _, gm := range groupsByTournament[m.ID] {
			var groupPlayers []*player.Player
			for _, gp := range gpByGroup[gm.ID] {
				if gp.Player != nil {
					p := toPlayer(gp.Player)
					if snapMap, ok := snapshotSinglesElo[m.ID]; ok {
						if snap, ok := snapMap[gp.PlayerID]; ok {
							p.SinglesElo = snap
						}
					}
					if snapMap, ok := snapshotDoublesElo[m.ID]; ok {
						if snap, ok := snapMap[gp.PlayerID]; ok {
							p.DoublesElo = snap
						}
					}
					groupPlayers = append(groupPlayers, p)
				} else if isTeamType {
					if tm, ok := teamMapDomain[gp.PlayerID]; ok {
						avgElo := int16(1000)
						tps := tm.Players
						if len(tps) > 0 {
							sum := int32(0)
							for _, tp := range tps {
								tpUID := uuid.MustParse(tp.ID)
								if m.Type == "doubles" || m.Type == "mixed_doubles" {
									if snapMap, ok := snapshotDoublesElo[m.ID]; ok {
										if e, ok := snapMap[tpUID]; ok {
											sum += int32(e)
										} else {
											sum += int32(tp.DoublesElo)
										}
									} else {
										sum += int32(tp.DoublesElo)
									}
								} else {
									if snapMap, ok := snapshotSinglesElo[m.ID]; ok {
										if e, ok := snapMap[tpUID]; ok {
											sum += int32(e)
										} else {
											sum += int32(tp.SinglesElo)
										}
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

		var tournamentIDPtr *string
		if m.TournamentID != nil {
			s := m.TournamentID.String()
			tournamentIDPtr = &s
		}

		matches := matchesByTournament[m.ID]
		if matches == nil {
			matches = []event.Match{}
		}

		sRules := make([]event.StageRule, len(m.StageRules))
		for idx, srm := range m.StageRules {
			sRules[idx] = stageRuleToDomain(srm)
		}

		events[i] = &event.Event{
			ID:     m.ID.String(),
			Name:   m.Name,
			Type:   m.Type,
			Format: m.Format,

			Status:               m.Status,
			EventCategory:        m.EventCategory,
			AgeCategory:          m.AgeCategory,
			StartDate:            m.StartDate,
			EndDate:              m.EndDate,
			GroupCount:           m.GroupCount,
			GroupPassCount:       m.GroupPassCount,
			LosersGroupPassCount: m.LosersGroupPassCount,
			BestExtraQualifiers:  m.BestExtraQualifiers,
			KnockoutFillSize:     m.KnockoutFillSize,
			RegistrationOpen:     m.RegistrationOpen,
			TournamentID:         tournamentIDPtr,
			SkipElo:              m.SkipElo,
			WinnerName:           m.WinnerName,
			Participants:         participantPlayers,
			Groups:               groups,
			Rules:                []event.Rule{},
			StageRules:           sRules,
			Matches:              matches,
			Teams:                teams,
			TeamFormat:           m.TeamFormat,
			NumTables:            m.NumTables,
			HasThirdPlaceMatch:   m.HasThirdPlaceMatch,
			Metrics:              m.Metrics,
			ManualSeedingLocked:  m.ManualSeedingLocked,
			SkipDivisionSplit:    m.SkipDivisionSplit,
			UseGenderDivisions:   m.UseGenderDivisions,
		}
	}
	return events, nil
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

func (r *EventRepository) UpdateParticipantElo(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewUpdate().
		TableExpr("event_participants").
		Set("elo_after_singles = ?, elo_after_doubles = ?", singlesElo, doublesElo).
		Where("event_id = ? AND player_id = ?", tID, pID).
		Exec(ctx)
	return err
}

// UpdateParticipantEloBefore corrects the Elo snapshot a participant was seeded
// with for this event (elo_before_singles/doubles), e.g. when the player's
// stored Elo was fixed after they were already registered.
func (r *EventRepository) UpdateParticipantEloBefore(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewUpdate().
		TableExpr("event_participants").
		Set("elo_before_singles = ?, elo_before_doubles = ?", singlesElo, doublesElo).
		Where("event_id = ? AND player_id = ?", tID, pID).
		Exec(ctx)
	return err
}

// UpdateParticipantsElo writes elo_after_singles/elo_after_doubles for every
// given player's row in this event in a single bulk statement rather than
// one UPDATE per player, to avoid N round-trips when finalizing Elo for a
// whole event's roster (see PlayerRepository.UpdateElo for the same pattern).
// ageCategory selects which of the player's Elo pools (see
// player.Player.EloFor) is written -- since each event_participants row
// belongs to exactly one event, which has exactly one age category, these
// columns always mean "the Elo pool that event's age category dictates",
// not necessarily the Open rating.
func (r *EventRepository) UpdateParticipantsElo(ctx context.Context, tournamentID string, ageCategory string, players []*player.Player) error {
	if len(players) == 0 {
		return nil
	}
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return err
	}

	models := make([]*EventParticipantModel, len(players))
	for i, p := range players {
		pID, err := uuid.Parse(p.ID)
		if err != nil {
			return err
		}
		singles, doubles := p.EloFor(ageCategory, "singles"), p.EloFor(ageCategory, "doubles")
		models[i] = &EventParticipantModel{EventID: tID, PlayerID: pID, EloAfterSingles: &singles, EloAfterDoubles: &doubles}
	}

	_, err = ExtractDB(ctx, r.db).NewUpdate().
		Model(&models).
		Column("elo_after_singles", "elo_after_doubles").
		Bulk().
		Exec(ctx)
	return err
}

// AddParticipant inserts a single player into event_participants, e.g. to
// enroll a newly-created player into a event outside of event creation.
func (r *EventRepository) AddParticipant(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	pinCode, err := r.generateUniqueParticipantPIN(ctx, tID)
	if err != nil {
		return err
	}
	model := &EventParticipantModel{
		EventID:          tID,
		PlayerID:         pID,
		Pin:              pinCode,
		EloBeforeSingles: &singlesElo,
		EloBeforeDoubles: &doublesElo,
	}
	var pm PlayerModel
	var ageCategory string
	err = ExtractDB(ctx, r.db).NewSelect().Model(&pm).Where("id = ?", pID).Scan(ctx)
	if err == nil {
		err = ExtractDB(ctx, r.db).NewSelect().TableExpr("events").Column("age_category").Where("id = ?", tID).Scan(ctx, &ageCategory)
	}
	switch {
	case err == nil:
		model.DivisionFloor = modelToPlayer(&pm).EntryDivisionFloor(ageCategory)
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewInsert().Model(model).Ignore().Exec(ctx)
	return err
}

// GetPreviousEloSnapshots returns each player's elo_before_<rankType> value
// from the single most recently finished tournament in the given age
// category ("open" or one of event.OrderedAgeCategories' youth brackets) --
// every child event sharing that tournament's tournament_id (or, for a
// standalone event with no parent tournament, just that one event). This is
// a global cutoff shared by every player, not each player's own latest
// event, so the rank-movement arrow always reflects "how did the last
// tournament change your rank" -- a player absent from that tournament
// simply has no arrow, rather than falling back to an older one. Players
// with no finished event in scope are absent from the map. Dedupes in Go
// rather than SQL DISTINCT ON, which SQLite (used in tests) doesn't
// support. The elo_before/after_singles/doubles columns themselves are not
// age-category-specific -- each event_participants row already belongs to
// exactly one event with exactly one age category, so scoping by
// e.age_category is what selects the right pool, not the column names.
func (r *EventRepository) GetPreviousEloSnapshots(ctx context.Context, rankType string, ageCategory string) (map[string]int16, error) {
	if ageCategory == "" {
		ageCategory = "open"
	}
	beforeCol, afterCol := "elo_before_singles", "elo_after_singles"
	if rankType == "doubles" {
		beforeCol, afterCol = "elo_before_doubles", "elo_after_doubles"
	}

	// The Open board also moves with the adult age-group events.
	ageCond, ageArg := "e.age_category = ?", ageCategory
	if ageCategory == "open" {
		ageCond, ageArg = "e.age_category NOT LIKE ?", "u%"
	}

	type latestEventRow struct {
		EventID      uuid.UUID     `bun:"event_id"`
		TournamentID uuid.NullUUID `bun:"tournament_id"`
	}
	var latest latestEventRow
	err := ExtractDB(ctx, r.db).NewSelect().
		TableExpr("event_participants AS ep").
		Join("JOIN events AS e ON e.id = ep.event_id").
		ColumnExpr("e.id AS event_id").
		ColumnExpr("e.tournament_id AS tournament_id").
		Where(fmt.Sprintf("ep.%s IS NOT NULL", beforeCol)).
		Where(fmt.Sprintf("ep.%s IS NOT NULL", afterCol)).
		Where(ageCond, ageArg).
		OrderExpr("e.start_date DESC").
		Limit(1).
		Scan(ctx, &latest)
	if err == sql.ErrNoRows {
		return map[string]int16{}, nil
	}
	if err != nil {
		return nil, err
	}

	type eloSnapshotRow struct {
		PlayerID uuid.UUID `bun:"player_id"`
		Elo      int16     `bun:"elo"`
	}
	var rows []eloSnapshotRow

	q := ExtractDB(ctx, r.db).NewSelect().
		TableExpr("event_participants AS ep").
		Join("JOIN events AS e ON e.id = ep.event_id").
		ColumnExpr("ep.player_id AS player_id").
		ColumnExpr(fmt.Sprintf("ep.%s AS elo", beforeCol)).
		Where(fmt.Sprintf("ep.%s IS NOT NULL", beforeCol)).
		Where(fmt.Sprintf("ep.%s IS NOT NULL", afterCol)).
		Where(ageCond, ageArg)
	if latest.TournamentID.Valid {
		q = q.Where("e.tournament_id = ?", latest.TournamentID.UUID)
	} else {
		q = q.Where("e.id = ?", latest.EventID)
	}
	if err := q.Scan(ctx, &rows); err != nil {
		return nil, err
	}

	out := make(map[string]int16, len(rows))
	for _, row := range rows {
		out[row.PlayerID.String()] = row.Elo // one row per player per event within the single latest tournament.
	}
	return out, nil
}

// SavePlacementResults persists each player's final tournament placement
// and Elo bonus for this event onto its event_participants row -- written
// once when the event finishes and never touched again by any later
// tournament, so it's a durable record of exactly where those bonus points
// came from (see event.PlacementRecord). Done as a single bulk statement
// rather than one UPDATE per player to avoid N round-trips (see
// PlayerRepository.UpdateElo for the same pattern); an invalid player ID
// within results is skipped rather than failing the whole batch.
func (r *EventRepository) SavePlacementResults(ctx context.Context, eventID string, results map[string]event.PlacementDetail) error {
	if len(results) == 0 {
		return nil
	}
	eID, err := uuid.Parse(eventID)
	if err != nil {
		return err
	}
	models := make([]*EventParticipantModel, 0, len(results))
	for playerID, detail := range results {
		pID, err := uuid.Parse(playerID)
		if err != nil {
			continue
		}
		placement, bonus := detail.Placement, detail.BonusElo
		models = append(models, &EventParticipantModel{EventID: eID, PlayerID: pID, Placement: &placement, PlacementBonusElo: &bonus})
	}
	if len(models) == 0 {
		return nil
	}

	_, err = ExtractDB(ctx, r.db).NewUpdate().
		Model(&models).
		Column("placement", "placement_bonus_elo").
		Bulk().
		Exec(ctx)
	return err
}

// GetPlacementHistoryByPlayerID returns every placement bonus a player has
// ever earned, across every event, newest tournament first.
func (r *EventRepository) GetPlacementHistoryByPlayerID(ctx context.Context, playerID string) ([]event.PlacementRecord, error) {
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return nil, err
	}

	type row struct {
		EventID   uuid.UUID `bun:"event_id"`
		EventName string    `bun:"event_name"`
		Placement string    `bun:"placement"`
		BonusElo  float64   `bun:"placement_bonus_elo"`
		StartDate time.Time `bun:"start_date"`
	}
	var rows []row
	if err := ExtractDB(ctx, r.db).NewSelect().
		TableExpr("event_participants AS ep").
		Join("JOIN events AS e ON e.id = ep.event_id").
		ColumnExpr("ep.event_id AS event_id").
		ColumnExpr("e.name AS event_name").
		ColumnExpr("ep.placement AS placement").
		ColumnExpr("ep.placement_bonus_elo AS placement_bonus_elo").
		ColumnExpr("e.start_date AS start_date").
		Where("ep.player_id = ? AND ep.placement_bonus_elo IS NOT NULL", pID).
		OrderExpr("e.start_date DESC").
		Scan(ctx, &rows); err != nil {
		return nil, err
	}

	out := make([]event.PlacementRecord, len(rows))
	for i, rw := range rows {
		out[i] = event.PlacementRecord{
			EventID:   rw.EventID.String(),
			EventName: rw.EventName,
			Placement: rw.Placement,
			BonusElo:  rw.BonusElo,
			Date:      rw.StartDate,
		}
	}
	return out, nil
}

// RemoveParticipant deletes a player from event_participants and any group they belong to.
func (r *EventRepository) RemoveParticipant(ctx context.Context, tournamentID string, playerID string) error {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		// Remove from group participants
		if _, err := tx.NewDelete().TableExpr("group_participants").
			Where("player_id = ? AND group_id IN (SELECT id FROM groups WHERE event_id = ?)", pID, tID).
			Exec(ctx); err != nil {
			return err
		}
		// Remove from event participants
		_, err = tx.NewDelete().TableExpr("event_participants").
			Where("event_id = ? AND player_id = ?", tID, pID).
			Exec(ctx)
		if err != nil {
			return err
		}
		return nil
	})
}

// generateUniqueParticipantPIN draws PINs until one is free in the event. A
// failed lookup is returned: retrying it forever would pin a CPU core.
func (r *EventRepository) generateUniqueParticipantPIN(ctx context.Context, tournamentID uuid.UUID) (string, error) {
	for {
		var b [4]byte
		_, _ = cryptorand.Read(b[:])
		pinVal := int(binary.BigEndian.Uint32(b[:]))%9000 + 1000
		pin := fmt.Sprintf("%04d", pinVal)
		count, err := ExtractDB(ctx, r.db).NewSelect().
			Model((*EventParticipantModel)(nil)).
			Where("event_id = ? AND pin = ?", tournamentID, pin).
			Count(ctx)
		if err != nil {
			return "", fmt.Errorf("check participant PIN: %w", err)
		}
		if count == 0 {
			return pin, nil
		}
	}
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

func (r *EventRepository) GetParticipantSnapshots(ctx context.Context, tournamentID string) ([]event.ParticipantSnapshot, error) {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return nil, err
	}

	var snapshots []EventParticipantModel
	err = ExtractDB(ctx, r.db).NewSelect().
		Model(&snapshots).
		Where("event_id = ?", tID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	domainSnaps := make([]event.ParticipantSnapshot, len(snapshots))
	for i, s := range snapshots {
		domainSnaps[i] = event.ParticipantSnapshot{
			PlayerID:          s.PlayerID.String(),
			Pin:               s.Pin,
			EloBeforeSingles:  s.EloBeforeSingles,
			EloAfterSingles:   s.EloAfterSingles,
			EloBeforeDoubles:  s.EloBeforeDoubles,
			EloAfterDoubles:   s.EloAfterDoubles,
			Placement:         s.Placement,
			PlacementBonusElo: s.PlacementBonusElo,
		}
	}
	return domainSnaps, nil
}

// GetParticipantPIN returns the PIN for a specific player in a specific event.
func (r *EventRepository) GetParticipantPIN(ctx context.Context, tournamentID, playerID string) (string, error) {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return "", err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return "", err
	}
	var part EventParticipantModel
	err = ExtractDB(ctx, r.db).NewSelect().
		Model(&part).
		Where("event_id = ? AND player_id = ?", tID, pID).
		Scan(ctx)
	if err != nil {
		return "", err
	}
	return part.Pin, nil
}

// GetParticipantPINsByTournament returns a map of playerID -> PIN for all participants in a event.
func (r *EventRepository) GetParticipantPINsByTournament(ctx context.Context, tournamentID string) (map[string]string, error) {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return nil, err
	}
	var parts []EventParticipantModel
	err = ExtractDB(ctx, r.db).NewSelect().
		Model(&parts).
		Column("player_id", "pin").
		Where("event_id = ?", tID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[string]string, len(parts))
	for _, p := range parts {
		result[p.PlayerID.String()] = p.Pin
	}
	return result, nil
}

// resolveTournamentGroupID maps an event ID to the officials scope it belongs to:
// the parent tournament's ID, or the event's own ID when it has no parent.
func (r *EventRepository) resolveTournamentGroupID(ctx context.Context, eventID string) (uuid.UUID, error) {
	eID, err := uuid.Parse(eventID)
	if err != nil {
		return uuid.UUID{}, err
	}
	var groupID uuid.UUID
	err = ExtractDB(ctx, r.db).NewSelect().Table("events").ColumnExpr("COALESCE(tournament_id, id)").
		Where("id = ?", eID).Scan(ctx, &groupID)
	if err != nil {
		return uuid.UUID{}, err
	}
	return groupID, nil
}

// GetParticipantOrOfficialByPIN checks both event participants and tournament officials for a matching PIN.
func (r *EventRepository) GetParticipantOrOfficialByPIN(ctx context.Context, tournamentID string, pin string) (string, error) {
	if pin == "" {
		return "", fmt.Errorf("empty pin")
	}

	var playerID string

	// Check participants
	err := ExtractDB(ctx, r.db).NewSelect().Table("event_participants").Column("player_id").
		Where("event_id = ? AND pin = ?", tournamentID, pin).Scan(ctx, &playerID)
	if err == nil && playerID != "" {
		return playerID, nil
	}

	// Check officials, scoped to the whole tournament rather than this one event
	groupID, err := r.resolveTournamentGroupID(ctx, tournamentID)
	if err == nil {
		err = ExtractDB(ctx, r.db).NewSelect().Table("event_officials").Column("player_id").
			Where("tournament_id = ? AND pin = ?", groupID, pin).Scan(ctx, &playerID)
		if err == nil && playerID != "" {
			return playerID, nil
		}
	}

	return "", fmt.Errorf("no participant or official found with the given PIN")
}

func (r *EventRepository) AddOfficial(ctx context.Context, tournamentID string, playerID string, pin string) error {
	groupID, err := r.resolveTournamentGroupID(ctx, tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	official := &EventOfficialModel{
		TournamentID: groupID,
		PlayerID:     pID,
		Pin:          pin,
	}
	_, err = ExtractDB(ctx, r.db).NewInsert().Model(official).On("CONFLICT (tournament_id, player_id) DO UPDATE").Set("pin = EXCLUDED.pin").Exec(ctx)
	return err
}

func (r *EventRepository) RemoveOfficial(ctx context.Context, tournamentID string, playerID string) error {
	groupID, err := r.resolveTournamentGroupID(ctx, tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewDelete().Model((*EventOfficialModel)(nil)).Where("tournament_id = ? AND player_id = ?", groupID, pID).Exec(ctx)
	return err
}

func (r *EventRepository) GetOfficials(ctx context.Context, tournamentID string) ([]event.ParticipantSnapshot, error) {
	groupID, err := r.resolveTournamentGroupID(ctx, tournamentID)
	if err != nil {
		return nil, err
	}
	var officials []EventOfficialModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&officials).Where("tournament_id = ?", groupID).Scan(ctx); err != nil {
		return nil, err
	}
	var snapshots []event.ParticipantSnapshot
	for _, o := range officials {
		snapshots = append(snapshots, event.ParticipantSnapshot{
			PlayerID: o.PlayerID.String(),
			Pin:      o.Pin,
		})
	}
	return snapshots, nil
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

// partnerFromModel converts a doubles partner row to a domain player; nil when absent.
func partnerFromModel(pm *PlayerModel) *player.Player {
	if pm == nil {
		return nil
	}
	return &player.Player{ID: pm.ID.String(), FirstName: pm.FirstName, LastName: pm.LastName, SinglesElo: pm.SinglesElo, DoublesElo: pm.DoublesElo}
}
