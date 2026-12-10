package bun

import (
	"context"
	"fmt"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

func (r *MatchRepository) GetSets(ctx context.Context, matchID string) ([]event.MatchSet, error) {
	var models []MatchSetModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&models).Where("match_id = ?", matchID).Order("set_number ASC").Scan(ctx); err != nil {
		return nil, err
	}
	sets := make([]event.MatchSet, len(models))
	for i, m := range models {
		sets[i] = event.MatchSet{Number: m.SetNumber, ScoreA: m.ScoreA, ScoreB: m.ScoreB}
	}
	return sets, nil
}

func (r *MatchRepository) GetState(ctx context.Context, matchID string) (*event.Match, error) {
	id, err := uuid.Parse(matchID)
	if err != nil {
		return nil, err
	}
	m, err := r.GetModelByID(ctx, id)
	if err != nil {
		return nil, err
	}
	team := func(first uuid.UUID, second *uuid.UUID) []*player.Player {
		players := []*player.Player{{ID: first.String()}}
		if second != nil {
			players = append(players, &player.Player{ID: second.String()})
		}
		return players
	}
	text := func(u *uuid.UUID) *string {
		if u == nil {
			return nil
		}
		s := u.String()
		return &s
	}
	state := &event.Match{
		ID: m.ID.String(), EventID: m.EventID.String(), MatchType: m.MatchType,
		TeamA: team(m.TeamAPlayer1ID, m.TeamAPlayer2ID), TeamB: team(m.TeamBPlayer1ID, m.TeamBPlayer2ID),
		Status: m.Status, IsForfeit: m.IsForfeit, Stage: m.Stage,
		TeamMatchID: text(m.TeamMatchID), RefereeID: text(m.RefereeID), TableNumber: m.TableNumber,
		UpdatedAt: m.UpdatedAt, DivisionID: m.DivisionID, Pin: m.Pin, RoundNumber: m.RoundNumber,
	}
	if m.WinnerTeam != nil {
		state.WinnerTeam = *m.WinnerTeam
	}
	return state, nil
}

// CountUnfinishedMatches counts matches still needing a result. A
// double-forfeit match is terminal (no one can advance the outcome any
// further) even though its status is "double_forfeit" rather than
// "finished", so it doesn't count as unfinished -- otherwise a division
// with a double forfeit anywhere in its bracket could never be finished.
func (r *MatchRepository) CountUnfinishedMatches(ctx context.Context, eventID string) (int, error) {
	tID, err := uuid.Parse(eventID)
	if err != nil {
		return 0, err
	}
	return countRows(ctx, ExtractDB(ctx, r.db).NewSelect().
		Model((*MatchModel)(nil)).
		Where("event_id = ?", tID).
		Where("status NOT IN (?)", bun.List([]event.Status{event.StatusFinished, event.StatusDoubleForfeit})).
		Where("team_match_id IS NULL"))
}

// CountFinishedMatches counts decided matches, including double forfeits --
// see CountUnfinishedMatches. Used to sanity-check that enough rounds have
// been played for the bracket size before allowing an event to finish.
func (r *MatchRepository) CountFinishedMatches(ctx context.Context, eventID string) (int, error) {
	tID, err := uuid.Parse(eventID)
	if err != nil {
		return 0, err
	}
	return countRows(ctx, ExtractDB(ctx, r.db).NewSelect().
		Model((*MatchModel)(nil)).
		Where("event_id = ?", tID).
		Where("status IN (?)", bun.List([]event.Status{event.StatusFinished, event.StatusDoubleForfeit})).
		Where("team_match_id IS NULL"))
}

// GroupStageFinished reports whether the event has group matches and all are
// finished (rubbers of a team tie don't count; the tie does).
func (r *MatchRepository) GroupStageFinished(ctx context.Context, eventID string) (bool, error) {
	tID, err := uuid.Parse(eventID)
	if err != nil {
		return false, err
	}
	group := func() *bun.SelectQuery {
		return ExtractDB(ctx, r.db).NewSelect().Model((*MatchModel)(nil)).
			Where("event_id = ? AND stage = 'group' AND team_match_id IS NULL", tID)
	}
	unfinished, err := countRows(ctx, group().Where("status <> ?", event.StatusFinished))
	if err != nil || unfinished > 0 {
		return false, err
	}
	total, err := countRows(ctx, group())
	return total > 0, err
}

// HasStartedOrFinishedMatches reports whether any match for the event has
// already been played or is being played, i.e. it's unsafe to wipe and regenerate.
func (r *MatchRepository) HasStartedOrFinishedMatches(ctx context.Context, eventID string) (bool, error) {
	tID, err := uuid.Parse(eventID)
	if err != nil {
		return false, err
	}
	count, err := countRows(ctx, ExtractDB(ctx, r.db).NewSelect().
		Model((*MatchModel)(nil)).
		Where("event_id = ?", tID).
		Where("status != ?", event.StatusScheduled))
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// maxMatchesListed caps GetAll: it loads every match in the database, so it must
// never grow with it. (Its only caller, GetMatchesUseCase, is currently unused;
// delete both together once the domain interface can change.)
const maxMatchesListed = 500

func (r *MatchRepository) GetAll(ctx context.Context) ([]*event.Match, error) {
	var models []MatchModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&models).Order("created_at DESC").Limit(maxMatchesListed).Scan(ctx); err != nil {
		return nil, err
	}

	if len(models) == 0 {
		return nil, nil
	}

	// 1. Collect all unique player IDs and match IDs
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

	// 2. Batch-load all players in a single query
	playerIDs := make([]uuid.UUID, 0, len(playerIDSet))
	for pid := range playerIDSet {
		playerIDs = append(playerIDs, pid)
	}

	playerCache := make(map[uuid.UUID]*player.Player)
	if len(playerIDs) > 0 {
		var playerModels []PlayerModel
		if err := ExtractDB(ctx, r.db).NewSelect().Model(&playerModels).Where("id IN (?)", bun.List(playerIDs)).Scan(ctx); err != nil {
			return nil, fmt.Errorf("load match players: %w", err)
		}
		for i := range playerModels {
			playerCache[playerModels[i].ID] = modelToPlayer(&playerModels[i])
		}
	}

	// 3. Batch-load all match sets in a single query
	var setModels []MatchSetModel
	setsByMatch := make(map[string][]event.MatchSet)
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&setModels).Where("match_id IN (?)", bun.List(matchIDs)).Order("set_number ASC").Scan(ctx); err == nil {
		for _, sm := range setModels {
			setsByMatch[sm.MatchID] = append(setsByMatch[sm.MatchID], event.MatchSet{
				Number: sm.SetNumber,
				ScoreA: sm.ScoreA,
				ScoreB: sm.ScoreB,
			})
		}
	}

	// 4. Assemble the domain matches
	matches := make([]*event.Match, 0, len(models))
	for _, m := range models {
		teamA := []*player.Player{}
		if p, ok := playerCache[m.TeamAPlayer1ID]; ok {
			teamA = append(teamA, p)
		}
		if m.TeamAPlayer2ID != nil {
			if p, ok := playerCache[*m.TeamAPlayer2ID]; ok {
				teamA = append(teamA, p)
			}
		}

		teamB := []*player.Player{}
		if p, ok := playerCache[m.TeamBPlayer1ID]; ok {
			teamB = append(teamB, p)
		}
		if m.TeamBPlayer2ID != nil {
			if p, ok := playerCache[*m.TeamBPlayer2ID]; ok {
				teamB = append(teamB, p)
			}
		}

		wt := ""
		if m.WinnerTeam != nil {
			wt = *m.WinnerTeam
		}

		var teamMatchIDPtr *string
		if m.TeamMatchID != nil {
			s := m.TeamMatchID.String()
			teamMatchIDPtr = &s
		}
		var refereeIDPtr *string
		if m.RefereeID != nil {
			s := m.RefereeID.String()
			refereeIDPtr = &s
		}

		matches = append(matches, &event.Match{
			ID:          m.ID.String(),
			EventID:     m.EventID.String(),
			MatchType:   m.MatchType,
			TeamA:       teamA,
			TeamB:       teamB,
			Status:      m.Status,
			IsForfeit:   m.IsForfeit,
			WinnerTeam:  wt,
			Sets:        setsByMatch[m.ID.String()],
			TeamMatchID: teamMatchIDPtr,
			Stage:       m.Stage,
			DivisionID:  m.DivisionID,
			UpdatedAt:   m.UpdatedAt,
			RefereeID:   refereeIDPtr,
			TableNumber: m.TableNumber,
			Pin:         m.Pin,
			EloDeltaA:   m.EloDeltaA,
			EloDeltaB:   m.EloDeltaB,
		})
	}
	return matches, nil
}

// GetOccupiedTablesByTournament finds tables occupied by any in-progress match across
// every event under the given parent tournament (shared physical tables across categories).
func (r *MatchRepository) GetOccupiedTablesByTournament(ctx context.Context, tournamentID string) ([]int, error) {
	var eids []uuid.UUID
	err := ExtractDB(ctx, r.db).NewSelect().
		Model((*EventModel)(nil)).
		Column("id").
		Where("tournament_id = ?", tournamentID).
		Scan(ctx, &eids)
	if err != nil || len(eids) == 0 {
		return nil, err
	}

	var activeMatches []MatchModel
	err = ExtractDB(ctx, r.db).NewSelect().
		Model(&activeMatches).
		Where("status = ? AND table_number IS NOT NULL", event.StatusInProgress).
		Where("event_id IN (?)", bun.List(eids)).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	occupied := make([]int, 0, len(activeMatches))
	for _, am := range activeMatches {
		if am.TableNumber != nil {
			occupied = append(occupied, *am.TableNumber)
		}
	}
	return occupied, nil
}

// GetOccupiedTablesByEvent finds tables occupied by any in-progress match within a single event.
func (r *MatchRepository) GetOccupiedTablesByEvent(ctx context.Context, eventID string) ([]int, error) {
	var activeMatches []MatchModel
	err := ExtractDB(ctx, r.db).NewSelect().
		Model(&activeMatches).
		Where("status = ? AND table_number IS NOT NULL", event.StatusInProgress).
		Where("event_id = ?", eventID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	occupied := make([]int, 0, len(activeMatches))
	for _, am := range activeMatches {
		if am.TableNumber != nil {
			occupied = append(occupied, *am.TableNumber)
		}
	}
	return occupied, nil
}

func (r *MatchRepository) GetByID(ctx context.Context, matchID string) (*event.Match, error) {
	mUUID, err := uuid.Parse(matchID)
	if err != nil {
		return nil, err
	}
	var model MatchModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&model).Where("id = ?", mUUID).Scan(ctx); err != nil {
		return nil, err
	}
	res, err := r.mapModelsToEntities(ctx, []MatchModel{model})
	if err != nil || len(res) == 0 {
		return nil, err
	}
	return res[0], nil
}

// GetInProgressMatchOnTable finds the match currently in progress on a table, scoped to
// either a single event (eventID) or every event under a tournament container (tournamentID).
func (r *MatchRepository) GetInProgressMatchOnTable(ctx context.Context, tableNumber int, eventID, tournamentID string) (*event.Match, error) {
	var model MatchModel
	q := ExtractDB(ctx, r.db).NewSelect().Model(&model).
		Where("status = ? AND table_number = ?", event.StatusInProgress, tableNumber)

	if eventID != "" {
		eUUID, err := uuid.Parse(eventID)
		if err != nil {
			return nil, err
		}
		q = q.Where("event_id = ?", eUUID)
	} else if tournamentID != "" {
		tUUID, err := uuid.Parse(tournamentID)
		if err != nil {
			return nil, err
		}
		q = q.Where("event_id IN (SELECT id FROM events WHERE tournament_id = ?)", tUUID)
	}

	if err := q.Limit(1).Scan(ctx); err != nil {
		return nil, err
	}
	res, err := r.mapModelsToEntities(ctx, []MatchModel{model})
	if err != nil || len(res) == 0 {
		return nil, err
	}
	return res[0], nil
}

func (r *MatchRepository) GetMatchByParticipants(ctx context.Context, eventID, p1ID, p2ID, stage string) (*event.Match, error) {
	ids, err := parseUUIDs(eventID, p1ID, p2ID)
	if err != nil {
		return nil, err
	}
	tUUID, p1UUID, p2UUID := ids[0], ids[1], ids[2]

	var model MatchModel
	err = r.selectByParticipants(ctx, ExtractDB(ctx, r.db), &model, tUUID, p1UUID, p2UUID, stage)

	if err != nil {
		return nil, err
	}

	res, err := r.mapModelsToEntities(ctx, []MatchModel{model})
	if err != nil || len(res) == 0 {
		return nil, err
	}
	return res[0], nil
}

func (r *MatchRepository) IsTableOccupiedByOtherMatch(ctx context.Context, matchID string, tableNumber int) (bool, error) {
	mUUID, err := uuid.Parse(matchID)
	if err != nil {
		return false, err
	}

	count, err := countRows(ctx, ExtractDB(ctx, r.db).NewSelect().Model((*MatchModel)(nil)).
		Where("status = ? AND table_number = ? AND id != ?", event.StatusInProgress, tableNumber, mUUID))

	if err != nil {
		return false, err
	}

	return count > 0, nil
}

// selectByParticipants loads the oldest top-level match between p1 and p2
// (either side, either order) in the given event stage. p1/p2 may be player
// IDs or team IDs.
func (r *MatchRepository) selectByParticipants(ctx context.Context, db bun.IDB, dest *MatchModel, eventID, p1, p2 uuid.UUID, stage string) error {
	ids1, err := participantIDs(ctx, db, p1)
	if err != nil {
		return err
	}
	ids2, err := participantIDs(ctx, db, p2)
	if err != nil {
		return err
	}
	return db.NewSelect().Model(dest).
		Where("event_id = ?", eventID).
		Where("team_match_id IS NULL").
		Where("((team_a_player_1_id IN (?) AND team_b_player_1_id IN (?)) OR (team_a_player_1_id IN (?) AND team_b_player_1_id IN (?)))",
			bun.List(ids1), bun.List(ids2), bun.List(ids2), bun.List(ids1)).
		Where("stage = ?", stage).
		OrderExpr("created_at ASC").
		Limit(1).
		Scan(ctx)
}
