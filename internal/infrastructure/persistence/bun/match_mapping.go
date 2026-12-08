package bun

import (
	"context"
	"fmt"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

func matchToModel(m *event.Match) (*MatchModel, error) {
	mID, err := uuid.Parse(m.ID)
	if err != nil {
		return nil, err
	}
	tID, err := uuid.Parse(m.EventID)
	if err != nil {
		return nil, err
	}
	if len(m.TeamA) == 0 || len(m.TeamB) == 0 {
		return nil, fmt.Errorf("match %s is missing its players", m.ID)
	}
	pA1, err := uuid.Parse(m.TeamA[0].ID)
	if err != nil {
		return nil, err
	}
	pB1, err := uuid.Parse(m.TeamB[0].ID)
	if err != nil {
		return nil, err
	}

	var teamMatchIDPtr *uuid.UUID
	if m.TeamMatchID != nil {
		uid, err := uuid.Parse(*m.TeamMatchID)
		if err != nil {
			return nil, err
		}
		teamMatchIDPtr = &uid
	}

	var refereeIDPtr *uuid.UUID
	if m.RefereeID != nil {
		uid, err := uuid.Parse(*m.RefereeID)
		if err != nil {
			return nil, err
		}
		refereeIDPtr = &uid
	}

	stage := m.Stage
	if stage == "" {
		stage = "group"
	}
	model := &MatchModel{
		ID:             mID,
		EventID:        tID,
		MatchType:      m.MatchType,
		TeamAPlayer1ID: pA1,
		TeamBPlayer1ID: pB1,
		Status:         m.Status,
		Stage:          stage,
		DivisionID:     m.DivisionID,
		RoundNumber:    1,
		TeamMatchID:    teamMatchIDPtr,
		RefereeID:      refereeIDPtr,
		TableNumber:    m.TableNumber,
		Pin:            m.Pin,
	}

	if len(m.TeamA) == 2 {
		pA2, err := uuid.Parse(m.TeamA[1].ID)
		if err != nil {
			return nil, err
		}
		model.TeamAPlayer2ID = &pA2
	}
	if len(m.TeamB) == 2 {
		pB2, err := uuid.Parse(m.TeamB[1].ID)
		if err != nil {
			return nil, err
		}
		model.TeamBPlayer2ID = &pB2
	}

	if m.WinnerTeam != "" {
		model.WinnerTeam = &m.WinnerTeam
	}

	return model, nil
}

func (r *MatchRepository) mapModelsToEntities(ctx context.Context, models []MatchModel) ([]*event.Match, error) {
	if len(models) == 0 {
		return nil, nil
	}

	playerIDSet := make(map[uuid.UUID]bool)
	matchIDs := make([]uuid.UUID, len(models))
	for i, m := range models {
		matchIDs[i] = m.ID
		playerIDSet[m.TeamAPlayer1ID] = true
		playerIDSet[m.TeamBPlayer1ID] = true
		if m.TeamAPlayer2ID != nil {
			playerIDSet[*m.TeamAPlayer2ID] = true
		}
		if m.TeamBPlayer2ID != nil {
			playerIDSet[*m.TeamBPlayer2ID] = true
		}
	}

	playerIDs := make([]uuid.UUID, 0, len(playerIDSet))
	for pid := range playerIDSet {
		playerIDs = append(playerIDs, pid)
	}

	playerCache := make(map[uuid.UUID]*player.Player)
	if len(playerIDs) > 0 {
		var playerModels []PlayerModel
		if err := ExtractDB(ctx, r.db).NewSelect().Model(&playerModels).Where("id IN (?)", bun.List(playerIDs)).Scan(ctx); err == nil {
			for i := range playerModels {
				playerCache[playerModels[i].ID] = modelToPlayer(&playerModels[i])
			}
		}
	}

	var allSets []MatchSetModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&allSets).Where("match_id IN (?)", bun.List(matchIDs)).Order("set_number ASC").Scan(ctx); err != nil {
		return nil, fmt.Errorf("load match sets: %w", err)
	}

	setsByMatch := make(map[string][]event.MatchSet)
	for _, s := range allSets {
		setsByMatch[s.MatchID] = append(setsByMatch[s.MatchID], event.MatchSet{
			Number: s.SetNumber,
			ScoreA: s.ScoreA,
			ScoreB: s.ScoreB,
		})
	}

	var results []*event.Match
	for _, m := range models {
		var teamA, teamB []*player.Player
		if p, ok := playerCache[m.TeamAPlayer1ID]; ok {
			teamA = append(teamA, p)
		}
		if m.TeamAPlayer2ID != nil {
			if p, ok := playerCache[*m.TeamAPlayer2ID]; ok {
				teamA = append(teamA, p)
			}
		}
		if p, ok := playerCache[m.TeamBPlayer1ID]; ok {
			teamB = append(teamB, p)
		}
		if m.TeamBPlayer2ID != nil {
			if p, ok := playerCache[*m.TeamBPlayer2ID]; ok {
				teamB = append(teamB, p)
			}
		}

		var teamMatchID *string
		if m.TeamMatchID != nil {
			idStr := m.TeamMatchID.String()
			teamMatchID = &idStr
		}

		var refereeID *string
		if m.RefereeID != nil {
			idStr := m.RefereeID.String()
			refereeID = &idStr
		}

		groupID := ""
		if m.GroupID != nil {
			groupID = *m.GroupID
		}
		nextMatchID := ""
		if m.NextMatchID != nil {
			nextMatchID = *m.NextMatchID
		}

		upd := m.UpdatedAt

		var proposedByPlayerID *string
		if m.ProposedByPlayerID != nil {
			idStr := m.ProposedByPlayerID.String()
			proposedByPlayerID = &idStr
		}

		results = append(results, &event.Match{
			ID:                 m.ID.String(),
			EventID:            m.EventID.String(),
			MatchType:          m.MatchType,
			TeamA:              teamA,
			TeamB:              teamB,
			Status:             m.Status,
			IsForfeit:          m.IsForfeit,
			WinnerTeam:         getString(m.WinnerTeam),
			Stage:              m.Stage,
			DivisionID:         m.DivisionID,
			RoundNumber:        m.RoundNumber,
			GroupID:            groupID,
			NextMatchID:        nextMatchID,
			NextMatchSlot:      m.NextMatchSlot,
			TeamMatchID:        teamMatchID,
			RefereeID:          refereeID,
			TableNumber:        m.TableNumber,
			Pin:                m.Pin,
			Sets:               setsByMatch[m.ID.String()],
			UpdatedAt:          upd,
			ProposedSets:       m.ProposedSets,
			ProposedByPlayerID: proposedByPlayerID,
			ProposedAt:         m.ProposedAt,
			EloDeltaA:          m.EloDeltaA,
			EloDeltaB:          m.EloDeltaB,
		})
	}
	return results, nil
}

func getString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// FindOrCreateMatch looks for an existing match between p1 and p2 in a tournament/stage,
// and creates one if it doesn't exist. Returns the match ID.
// participantIDs expands a participant ID into every ID a stored match may
// carry for it. Board cards and score forms for doubles/teams events identify
// a side by its team ID, but matches.team_*_player_1_id references one of the
// team's players -- so a lookup by the raw team ID never found the existing
// match, and every save (e.g. each Forfeit click) inserted a duplicate.
func participantIDs(ctx context.Context, db bun.IDB, id uuid.UUID) ([]uuid.UUID, error) {
	ids := []uuid.UUID{id}
	var members []TeamPlayerModel
	if err := db.NewSelect().Model(&members).Where("team_id = ?", id).Scan(ctx); err != nil {
		return nil, err
	}
	for _, m := range members {
		ids = append(ids, m.PlayerID)
	}
	return ids, nil
}
