package bun

import (
	"context"
	cryptorand "crypto/rand"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"table-tennis-backend/internal/domain/pin"

	"time"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

type MatchModel struct {
	bun.BaseModel `bun:"table:matches"`

	ID             uuid.UUID  `bun:"id,pk,type:uuid"`
	EventID        uuid.UUID  `bun:"event_id,notnull"`
	MatchType      string     `bun:"match_type,notnull,default:'singles'"`
	TeamAPlayer1ID uuid.UUID  `bun:"team_a_player_1_id,notnull"`
	TeamAPlayer2ID *uuid.UUID `bun:"team_a_player_2_id"`
	TeamBPlayer1ID uuid.UUID  `bun:"team_b_player_1_id,notnull"`
	TeamBPlayer2ID *uuid.UUID `bun:"team_b_player_2_id"`
	Status         string     `bun:"status,notnull,default:'scheduled'"`
	IsForfeit      bool       `bun:"is_forfeit,notnull,default:false"`
	WinnerTeam     *string    `bun:"winner_team"`
	Stage          string     `bun:"stage,notnull,default:'group'"`
	DivisionID     string     `bun:"division_id"`
	RoundNumber    int        `bun:"round_number,notnull,default:1"`
	GroupID        *string    `bun:"group_id"`
	NextMatchID    *string    `bun:"next_match_id"`
	NextMatchSlot  string     `bun:"next_match_slot,default:'A'"`
	TeamMatchID    *uuid.UUID `bun:"team_match_id,type:uuid"`
	RefereeID      *uuid.UUID `bun:"referee_id,type:uuid"`
	TableNumber    *int       `bun:"table_number"`
	Pin            string     `bun:"pin,nullzero"`
	CreatedAt      time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt      *time.Time `bun:"updated_at,nullzero"`

	// EloDeltaA/EloDeltaB are the Elo points gained/lost by team A/B from
	// this match, set once Elo is applied for the owning event.
	EloDeltaA *float64 `bun:"elo_delta_a"`
	EloDeltaB *float64 `bun:"elo_delta_b"`

	// ProposedSets/ProposedByPlayerID/ProposedAt stage a player-submitted
	// score awaiting confirmation (opposing player or admin) — see
	// MatchRepository.ProposeScore/ClearScoreProposal.
	ProposedSets       []event.MatchSet `bun:"proposed_sets,type:jsonb,nullzero"`
	ProposedByPlayerID *uuid.UUID       `bun:"proposed_by_player_id,type:uuid"`
	ProposedAt         *time.Time       `bun:"proposed_at"`

	Sets         []MatchSetModel `bun:"rel:has-many,join:id=match_id"`
	TeamAPlayer1 *PlayerModel    `bun:"rel:belongs-to,join:team_a_player_1_id=id"`
	TeamBPlayer1 *PlayerModel    `bun:"rel:belongs-to,join:team_b_player_1_id=id"`
	TeamAPlayer2 *PlayerModel    `bun:"rel:belongs-to,join:team_a_player_2_id=id"`
	TeamBPlayer2 *PlayerModel    `bun:"rel:belongs-to,join:team_b_player_2_id=id"`
}

type MatchSetModel struct {
	bun.BaseModel `bun:"table:match_sets"`

	ID        string `bun:"id,pk"`
	MatchID   string `bun:"match_id,notnull"`
	SetNumber int    `bun:"set_number,notnull"`
	ScoreA    int    `bun:"score_a,notnull"`
	ScoreB    int    `bun:"score_b,notnull"`
}

type MatchRepository struct {
	db         *bun.DB
	playerRepo *PlayerRepository
}

func NewMatchRepository(db *bun.DB, playerRepo *PlayerRepository) *MatchRepository {
	return &MatchRepository{db: db, playerRepo: playerRepo}
}

func (r *MatchRepository) DB() *bun.DB { return r.db }

func (r *MatchRepository) GenerateUniquePin(ctx context.Context) string {
	failures := 0
	for {
		var b [4]byte
		_, _ = cryptorand.Read(b[:])
		// Generate a 4-digit PIN (1000–9999) using crypto/rand
		pinVal := int(binary.BigEndian.Uint32(b[:]))%9000 + 1000
		pinStr := fmt.Sprintf("%d", pinVal)
		count, err := countRows(ctx, ExtractDB(ctx, r.db).NewSelect().
			Model((*MatchModel)(nil)).
			Where("pin = ?", pinStr).
			Where("status != 'finished'"))
		if err == nil && count == 0 {
			return pinStr
		}
		// A lasting query error must not spin forever; the write that
		// follows reports it.
		if err != nil {
			if failures++; failures >= 5 {
				return pinStr
			}
		}
	}
}

func (r *MatchRepository) Save(ctx context.Context, m *event.Match) error {
	return r.SaveAll(ctx, []*event.Match{m})
}

// SaveAll writes several matches in one statement, giving a PIN to each that has
// none.
func (r *MatchRepository) SaveAll(ctx context.Context, matches []*event.Match) error {
	if len(matches) == 0 {
		return nil
	}
	models := make([]*MatchModel, len(matches))
	var unpinned []int
	for i, m := range matches {
		model, err := matchToModel(m)
		if err != nil {
			return err
		}
		models[i] = model
		if m.Pin == "" {
			unpinned = append(unpinned, i)
		}
	}
	for i, p := range r.freePins(ctx, len(unpinned)) {
		matches[unpinned[i]].Pin, models[unpinned[i]].Pin = p, p
	}

	_, err := ExtractDB(ctx, r.db).NewInsert().Model(&models).
		On("CONFLICT (id) DO UPDATE").
		Set("status = EXCLUDED.status, winner_team = EXCLUDED.winner_team, referee_id = EXCLUDED.referee_id, table_number = EXCLUDED.table_number, pin = EXCLUDED.pin, team_a_player_1_id = EXCLUDED.team_a_player_1_id, team_b_player_1_id = EXCLUDED.team_b_player_1_id, team_a_player_2_id = EXCLUDED.team_a_player_2_id, team_b_player_2_id = EXCLUDED.team_b_player_2_id").
		Exec(ctx)
	return err
}

// freePins returns n different PINs that no unfinished match is using, checking
// them all with one query.
func (r *MatchRepository) freePins(ctx context.Context, n int) []string {
	tried := map[string]bool{}
	var free []string
	for failures := 0; len(free) < n; {
		batch := make([]string, n-len(free))
		for i := range batch {
			batch[i] = pin.UniqueInBatch(tried)
		}
		var taken []string
		err := ExtractDB(ctx, r.db).NewSelect().Model((*MatchModel)(nil)).Column("pin").
			Where("pin IN (?)", bun.List(batch)).Where("status != 'finished'").Scan(ctx, &taken)
		// A lasting query error must not spin forever; the write that
		// follows reports it.
		if err != nil {
			if failures++; failures >= 5 {
				return append(free, batch...)
			}
			continue
		}
		for _, p := range batch {
			if !slices.Contains(taken, p) {
				free = append(free, p)
			}
		}
	}
	return free
}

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

// GetByID fetches a match model (without player resolution) for score updates.
func (r *MatchRepository) GetModelByID(ctx context.Context, id uuid.UUID) (*MatchModel, error) {
	m := new(MatchModel)
	if err := ExtractDB(ctx, r.db).NewSelect().Model(m).Where("id = ?", id).Scan(ctx); err != nil {
		return nil, err
	}
	return m, nil
}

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

// ProposeScore stages a player-submitted score on the match without
// finalizing it (unlike UpdateScore, which is immediate-finalize for the
// admin/QR paths). The proposed sets must resolve to a winner under the
// given stage rule — a partial/inconclusive score can't be proposed.
func (r *MatchRepository) ProposeScore(ctx context.Context, matchID string, sets []event.MatchSet, proposedByPlayerID string, stageRule event.StageRule) error {
	id, err := uuid.Parse(matchID)
	if err != nil {
		return err
	}
	proposerID, err := uuid.Parse(proposedByPlayerID)
	if err != nil {
		return err
	}

	needed, winsA, winsB := stageRule.SetWins(sets)
	if winsA < needed && winsB < needed {
		return fmt.Errorf("proposed sets do not resolve to a winner")
	}

	now := time.Now()
	_, err = ExtractDB(ctx, r.db).NewUpdate().
		Model((*MatchModel)(nil)).
		Set("proposed_sets = ?", sets).
		Set("proposed_by_player_id = ?", proposerID).
		Set("proposed_at = ?", now).
		Where("id = ?", id).
		Exec(ctx)
	return err
}

// ClearScoreProposal wipes any staged proposal on a match, either because it
// was rejected (letting the other side re-propose) or because it was just
// confirmed and finalized via the existing UpdateScore path.
func (r *MatchRepository) ClearScoreProposal(ctx context.Context, matchID string) error {
	id, err := uuid.Parse(matchID)
	if err != nil {
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewUpdate().
		Model((*MatchModel)(nil)).
		Set("proposed_sets = NULL").
		Set("proposed_by_player_id = NULL").
		Set("proposed_at = NULL").
		Where("id = ?", id).
		Exec(ctx)
	return err
}

// UpdateScore replaces all set scores, resolves winner, persists, updates players' Elo,
// and advances the winner into the next match if configured.
func (r *MatchRepository) UpdateScore(ctx context.Context, idStr string, sets []event.MatchSet, stageRule event.StageRule, isForfeit bool) error {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return err
	}

	m, err := r.GetModelByID(ctx, id)
	if err != nil {
		return err
	}

	m.IsForfeit = isForfeit

	// Resolve winner count
	needed, winsA, winsB := stageRule.SetWins(sets)

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		// Replace sets. A forfeit's 11-0 sets only exist to pick a winner
		// through the normal StageRule.SetWins path above (so it advances the
		// bracket like any other finish) -- they're fabricated, not real
		// play, so nothing is persisted for them: no set rows means no fake
		// score to show, and every set/point stat naturally reads 0 for this
		// match without needing to special-case IsForfeit anywhere else.
		if _, err := tx.NewDelete().TableExpr("match_sets").Where("match_id = ?", id).Exec(ctx); err != nil {
			return err
		}
		if len(sets) > 0 && !isForfeit {
			setModels := make([]MatchSetModel, len(sets))
			for i, s := range sets {
				setModels[i] = MatchSetModel{
					ID:        uuid.New().String(),
					MatchID:   id.String(),
					SetNumber: s.Number,
					ScoreA:    s.ScoreA,
					ScoreB:    s.ScoreB,
				}
			}
			if _, err := tx.NewInsert().Model(&setModels).Exec(ctx); err != nil {
				return err
			}
		}

		// Determine if match is finished
		if winsA >= needed || winsB >= needed {
			winner := "A"
			if winsB >= needed {
				winner = "B"
			}
			m.WinnerTeam = &winner
			m.Status = "finished"

			// Advance winner to next match slot if configured
			if m.NextMatchID != nil {
				nextID, _ := uuid.Parse(*m.NextMatchID)
				winnedPlayerID := m.TeamAPlayer1ID
				if winner == "B" {
					winnedPlayerID = m.TeamBPlayer1ID
				}
				if m.NextMatchSlot == "A" {
					if _, err := tx.NewUpdate().TableExpr("matches").Set("team_a_player_1_id = ?, status = 'scheduled'", winnedPlayerID).Where("id = ? AND status = 'scheduled'", nextID).Exec(ctx); err != nil {
						return err
					}
				} else {
					if _, err := tx.NewUpdate().TableExpr("matches").Set("team_b_player_1_id = ?, status = 'scheduled'", winnedPlayerID).Where("id = ? AND status = 'scheduled'", nextID).Exec(ctx); err != nil {
						return err
					}
				}
			}
		} else {
			m.Status = "in_progress"
		}

		now := time.Now()
		m.UpdatedAt = &now
		_, err = tx.NewUpdate().Model(m).WherePK().Column("status", "winner_team", "is_forfeit", "updated_at").Exec(ctx)
		if err != nil {
			return err
		}

		// Update team match status if this was a sub-match
		if m.TeamMatchID != nil {
			var siblingMatches []MatchModel
			if err := tx.NewSelect().Model(&siblingMatches).Where("team_match_id = ?", m.TeamMatchID).Scan(ctx); err != nil {
				return err
			}

			subWinsA, subWinsB := 0, 0
			for _, sm := range siblingMatches {
				if sm.ID == m.ID {
					// Always use in-memory state for current match (transaction may not reflect update yet)
					if m.Status == "finished" && m.WinnerTeam != nil {
						if *m.WinnerTeam == "A" {
							subWinsA++
						} else if *m.WinnerTeam == "B" {
							subWinsB++
						}
					}
					continue
				}
				if sm.Status == "finished" && sm.WinnerTeam != nil {
					if *sm.WinnerTeam == "A" {
						subWinsA++
					} else if *sm.WinnerTeam == "B" {
						subWinsB++
					}
				}
			}
			// If current match wasn't in sibling list at all, count it
			if len(siblingMatches) == 0 || !containsMatch(siblingMatches, m.ID) {
				if m.Status == "finished" && m.WinnerTeam != nil {
					if *m.WinnerTeam == "A" {
						subWinsA++
					} else if *m.WinnerTeam == "B" {
						subWinsB++
					}
				}
			}

			parentMatch := new(MatchModel)
			if err := tx.NewSelect().Model(parentMatch).Where("id = ?", m.TeamMatchID).Scan(ctx); err == nil {
				parentMatch.Status = "in_progress"
				if w := event.TeamMatchWinner(subWinsA, subWinsB); w != "" {
					parentMatch.WinnerTeam = &w
					parentMatch.Status = "finished"
				}
				pNow := time.Now()
				parentMatch.UpdatedAt = &pNow
				if _, err := tx.NewUpdate().Model(parentMatch).WherePK().Column("status", "winner_team", "updated_at").Exec(ctx); err != nil {
					return err
				}

				// When the team match is decided, reset remaining unplayed sub-matches to 'scheduled'
				// so they don't appear as "in_progress" in the bracket
				if parentMatch.Status == "finished" {
					if _, err := tx.NewUpdate().TableExpr("matches").
						Set("status = 'scheduled'").
						Where("team_match_id = ? AND status = 'in_progress' AND id != ?", m.TeamMatchID, m.ID).
						Exec(ctx); err != nil {
						return err
					}
				}

				// Advance winner of the team matchup
				if parentMatch.Status == "finished" && parentMatch.NextMatchID != nil {
					nextID, _ := uuid.Parse(*parentMatch.NextMatchID)
					winnedTeamID := parentMatch.TeamAPlayer1ID
					if *parentMatch.WinnerTeam == "B" {
						winnedTeamID = parentMatch.TeamBPlayer1ID
					}
					if parentMatch.NextMatchSlot == "A" {
						if _, err := tx.NewUpdate().TableExpr("matches").Set("team_a_player_1_id = ?, status = 'scheduled'", winnedTeamID).Where("id = ? AND status = 'scheduled'", nextID).Exec(ctx); err != nil {
							return err
						}
					} else {
						if _, err := tx.NewUpdate().TableExpr("matches").Set("team_b_player_1_id = ?, status = 'scheduled'", winnedTeamID).Where("id = ? AND status = 'scheduled'", nextID).Exec(ctx); err != nil {
							return err
						}
					}
				}
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}

		return nil
	})
}

// DoubleForfeit marks a match as a no-contest: both sides defaulted, so the
// match is finalized with no winner, no sets, no Elo, and no bracket
// advancement. Existing consumers only branch on WinnerTeam once they've
// already confirmed Status == "finished", so a distinct "double_forfeit"
// status keeps this outcome invisible to standings/Elo/bracket logic
// without needing to touch each of them.
func (r *MatchRepository) DoubleForfeit(ctx context.Context, idStr string) error {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return err
	}

	m, err := r.GetModelByID(ctx, id)
	if err != nil {
		return err
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().TableExpr("match_sets").Where("match_id = ?", id).Exec(ctx); err != nil {
			return err
		}

		m.Status = "double_forfeit"
		m.WinnerTeam = nil
		now := time.Now()
		m.UpdatedAt = &now
		_, err = tx.NewUpdate().Model(m).WherePK().Column("status", "winner_team", "updated_at").Exec(ctx)
		return err
	})
}

func containsMatch(matches []MatchModel, id uuid.UUID) bool {
	for _, m := range matches {
		if m.ID == id {
			return true
		}
	}
	return false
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
		Where("status NOT IN (?)", bun.List([]string{"finished", "double_forfeit"})).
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
		Where("status IN (?)", bun.List([]string{"finished", "double_forfeit"})).
		Where("team_match_id IS NULL"))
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
		Where("status != ?", "scheduled"))
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// DeleteByEvent removes all matches (and their sets) for an event.
// Callers must ensure no match has been started/finished first.
// DeleteMatches removes the given matches and their sets.
func (r *MatchRepository) DeleteMatches(ctx context.Context, matchIDs []string) error {
	if len(matchIDs) == 0 {
		return nil
	}
	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().TableExpr("match_sets").Where("match_id IN (?)", bun.List(matchIDs)).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewDelete().TableExpr("matches").Where("id IN (?)", bun.List(matchIDs)).Exec(ctx)
		return err
	})
}

func (r *MatchRepository) DeleteByEvent(ctx context.Context, eventID string) error {
	tID, err := uuid.Parse(eventID)
	if err != nil {
		return err
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().TableExpr("match_sets").
			Where("match_id IN (SELECT id FROM matches WHERE event_id = ?)", tID).Exec(ctx); err != nil {
			return err
		}
		// Clear self-referencing FKs before deleting matches
		if _, err := tx.NewUpdate().TableExpr("matches").
			Set("next_match_id = NULL, team_match_id = NULL").
			Where("event_id = ?", tID).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().TableExpr("matches").
			Where("event_id = ?", tID).Exec(ctx); err != nil {
			return err
		}

		return nil
	})
}

func (r *MatchRepository) GetAll(ctx context.Context) ([]*event.Match, error) {
	var models []MatchModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&models).Order("created_at DESC").Scan(ctx); err != nil {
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
		Where("status = 'in_progress' AND table_number IS NOT NULL").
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
		Where("status = 'in_progress' AND table_number IS NOT NULL").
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
		Where("status = 'in_progress' AND table_number = ?", tableNumber)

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
	tUUID, err := uuid.Parse(eventID)
	if err != nil {
		return nil, err
	}
	p1UUID, err := uuid.Parse(p1ID)
	if err != nil {
		return nil, err
	}
	p2UUID, err := uuid.Parse(p2ID)
	if err != nil {
		return nil, err
	}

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
		Where("status = 'in_progress' AND table_number = ? AND id != ?", tableNumber, mUUID))

	if err != nil {
		return false, err
	}

	return count > 0, nil
}

// FinishMatch atomically marks a match finished, advances the winner in the bracket,
// and aggregates team-match sub-win counts — all within a single DB transaction.
func (r *MatchRepository) FinishMatch(ctx context.Context, cmd event.FinishMatchCommand) error {
	mUUID, err := uuid.Parse(cmd.MatchID)
	if err != nil {
		return err
	}

	mModel, err := r.GetModelByID(ctx, mUUID)
	if err != nil {
		return err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no-op once committed

	now := time.Now()
	mModel.Status = "finished"
	mModel.WinnerTeam = &cmd.WinnerTeam
	mModel.UpdatedAt = &now

	if _, err = tx.NewUpdate().Model(mModel).WherePK().Column("status", "winner_team", "updated_at").Exec(ctx); err != nil {
		return err
	}

	// Advance winner to next bracket slot
	if mModel.NextMatchID != nil {
		nextID, _ := uuid.Parse(*mModel.NextMatchID)
		winnerPlayerID := mModel.TeamAPlayer1ID
		if cmd.WinnerTeam == "B" {
			winnerPlayerID = mModel.TeamBPlayer1ID
		}
		if mModel.NextMatchSlot == "A" {
			if _, err := tx.NewUpdate().TableExpr("matches").
				Set("team_a_player_1_id = ?, status = 'scheduled'", winnerPlayerID).
				Where("id = ? AND status = 'scheduled'", nextID).Exec(ctx); err != nil {
				return err
			}
		} else {
			if _, err := tx.NewUpdate().TableExpr("matches").
				Set("team_b_player_1_id = ?, status = 'scheduled'", winnerPlayerID).
				Where("id = ? AND status = 'scheduled'", nextID).Exec(ctx); err != nil {
				return err
			}
		}
	}

	// Aggregate team-match sub-wins
	if mModel.TeamMatchID != nil {
		var siblingMatches []MatchModel
		if err := tx.NewSelect().Model(&siblingMatches).Where("team_match_id = ?", mModel.TeamMatchID).Scan(ctx); err != nil {
			return err
		}

		subWinsA, subWinsB := 0, 0
		for _, sm := range siblingMatches {
			winner := cmd.WinnerTeam
			if sm.ID != mModel.ID {
				if sm.Status != "finished" || sm.WinnerTeam == nil {
					continue
				}
				winner = *sm.WinnerTeam
			}
			if winner == "A" {
				subWinsA++
			} else {
				subWinsB++
			}
		}

		parentMatch := new(MatchModel)
		if err := tx.NewSelect().Model(parentMatch).Where("id = ?", mModel.TeamMatchID).Scan(ctx); err == nil {
			pNow := time.Now()
			parentMatch.Status = "in_progress"
			if w := event.TeamMatchWinner(subWinsA, subWinsB); w != "" {
				parentMatch.WinnerTeam = &w
				parentMatch.Status = "finished"
			}
			parentMatch.UpdatedAt = &pNow
			if _, err := tx.NewUpdate().Model(parentMatch).WherePK().Column("status", "winner_team", "updated_at").Exec(ctx); err != nil {
				return err
			}

			if parentMatch.Status == "finished" {
				if _, err := tx.NewUpdate().TableExpr("matches").
					Set("status = 'scheduled'").
					Where("team_match_id = ? AND status = 'in_progress' AND id != ?", mModel.TeamMatchID, mModel.ID).
					Exec(ctx); err != nil {
					return err
				}

				if parentMatch.NextMatchID != nil {
					nextID, _ := uuid.Parse(*parentMatch.NextMatchID)
					winnerTeamID := parentMatch.TeamAPlayer1ID
					if *parentMatch.WinnerTeam == "B" {
						winnerTeamID = parentMatch.TeamBPlayer1ID
					}
					if parentMatch.NextMatchSlot == "A" {
						if _, err := tx.NewUpdate().TableExpr("matches").
							Set("team_a_player_1_id = ?, status = 'scheduled'", winnerTeamID).
							Where("id = ? AND status = 'scheduled'", nextID).Exec(ctx); err != nil {
							return err
						}
					} else {
						if _, err := tx.NewUpdate().TableExpr("matches").
							Set("team_b_player_1_id = ?, status = 'scheduled'", winnerTeamID).
							Where("id = ? AND status = 'scheduled'", nextID).Exec(ctx); err != nil {
							return err
						}
					}
				}
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}

	return tx.Commit()
}

// UpdateEloDeltas persists the per-match Elo points gained/lost by each
// team, for every match in one statement, computed once Elo is applied for
// the owning event (see FinishTournamentUseCase/RecalculateTournamentEloUseCase).
// Done as a single bulk statement rather than one UPDATE per match to avoid
// N round-trips when recalculating Elo for a whole event (see
// PlayerRepository.UpdateElo for the same pattern).
func (r *MatchRepository) UpdateEloDeltas(ctx context.Context, updates []event.EloDeltaUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	models := make([]*MatchModel, len(updates))
	for i, u := range updates {
		mUUID, err := uuid.Parse(u.MatchID)
		if err != nil {
			return err
		}
		models[i] = &MatchModel{ID: mUUID, EloDeltaA: u.DeltaA, EloDeltaB: u.DeltaB}
	}

	_, err := ExtractDB(ctx, r.db).NewUpdate().
		Model(&models).
		Column("elo_delta_a", "elo_delta_b").
		Bulk().
		Exec(ctx)
	return err
}

func (r *MatchRepository) UpdateMetadata(ctx context.Context, matchID string, refereeID *string, tableNumber *int) error {
	mUUID, err := uuid.Parse(matchID)
	if err != nil {
		return err
	}

	var refUUID *uuid.UUID
	if refereeID != nil {
		u, err := uuid.Parse(*refereeID)
		if err == nil {
			refUUID = &u
		}
	}

	_, err = ExtractDB(ctx, r.db).NewUpdate().Model((*MatchModel)(nil)).
		Set("referee_id = ?", refUUID).
		Set("table_number = ?", tableNumber).
		Where("id = ?", mUUID).
		Exec(ctx)

	return err
}

// ResetMatch reverts a match back to "scheduled", clearing its sets, winner, and table
// assignment, atomically.
func (r *MatchRepository) ResetMatch(ctx context.Context, matchID string) error {
	mUUID, err := uuid.Parse(matchID)
	if err != nil {
		return err
	}
	now := time.Now()

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().TableExpr("match_sets").Where("match_id = ?", mUUID).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewUpdate().Model((*MatchModel)(nil)).
			Set("status = 'scheduled'").
			Set("winner_team = NULL").
			Set("table_number = NULL").
			Set("updated_at = ?", now).
			Where("id = ?", mUUID).
			Exec(ctx)
		return err
	})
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

func (r *MatchRepository) FindOrCreateMatch(ctx context.Context, eventID, p1ID, p2ID, stage, matchType string) (string, error) {
	tUUID, err := uuid.Parse(eventID)
	if err != nil {
		return "", err
	}
	p1UUID, err := uuid.Parse(p1ID)
	if err != nil {
		return "", err
	}
	p2UUID, err := uuid.Parse(p2ID)
	if err != nil {
		return "", err
	}

	var existing MatchModel
	err = r.selectByParticipants(ctx, r.db, &existing, tUUID, p1UUID, p2UUID, stage)
	if err == nil {
		return existing.ID.String(), nil
	}
	// Creating after a failed lookup could duplicate the match.
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}

	// Not found. Team matches are keyed by a member player's ID (matches.team_*_player_1_id
	// references players), so resolve the incoming team IDs to one.
	if matchType == "teams" {
		for _, id := range []*uuid.UUID{&p1UUID, &p2UUID} {
			var tp TeamPlayerModel
			err := r.db.NewSelect().Model(&tp).Where("team_id = ?", *id).OrderExpr("player_id").Limit(1).Scan(ctx)
			if err == nil {
				*id = tp.PlayerID
			} else if !errors.Is(err, sql.ErrNoRows) {
				return "", err
			}
		}
	}

	// Not found — create it
	newID := uuid.New()
	pin := r.GenerateUniquePin(ctx)
	model := &MatchModel{
		ID:             newID,
		EventID:        tUUID,
		MatchType:      matchType,
		TeamAPlayer1ID: p1UUID,
		TeamBPlayer1ID: p2UUID,
		Status:         "scheduled",
		Stage:          stage,
		Pin:            pin,
	}
	if _, err = r.db.NewInsert().Model(model).Exec(ctx); err != nil {
		return "", err
	}
	return newID.String(), nil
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

	// Idempotency: if subs already exist, do nothing
	var count int
	count, err = countRows(ctx, ExtractDB(ctx, r.db).NewSelect().Model((*MatchModel)(nil)).Where("team_match_id = ?", parentUUID))
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	if len(cmd.TeamAPlayers) == 0 || len(cmd.TeamBPlayers) == 0 {
		return fmt.Errorf("both teams must have players to create sub-matches")
	}

	teamFormat := cmd.TeamFormat
	if teamFormat == "" {
		teamFormat = "olympic"
	}

	p1A, _ := uuid.Parse(cmd.TeamAPlayers[0])
	p1B, _ := uuid.Parse(cmd.TeamBPlayers[0])

	models := make([]MatchModel, 5)
	for order := 1; order <= 5; order++ {
		matchType := "singles"
		if (teamFormat == "olympic" && order == 1) || (teamFormat == "corbillon" && order == 3) {
			matchType = "doubles"
		}
		pin := r.GenerateUniquePin(ctx)
		models[order-1] = MatchModel{
			ID:             uuid.New(),
			EventID:        tUUID,
			MatchType:      matchType,
			TeamAPlayer1ID: p1A,
			TeamBPlayer1ID: p1B,
			Status:         "scheduled",
			Stage:          cmd.Stage,
			RoundNumber:    order,
			TeamMatchID:    &parentUUID,
			Pin:            pin,
		}
	}

	_, err = ExtractDB(ctx, r.db).NewInsert().Model(&models).Exec(ctx)
	return err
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
