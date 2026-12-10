package bun

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"table-tennis-backend/internal/domain/pin"

	"time"

	"table-tennis-backend/internal/domain/event"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
)

type MatchModel struct {
	bun.BaseModel `bun:"table:matches"`

	ID             uuid.UUID    `bun:"id,pk,type:uuid"`
	EventID        uuid.UUID    `bun:"event_id,notnull"`
	MatchType      string       `bun:"match_type,notnull,default:'singles'"`
	TeamAPlayer1ID uuid.UUID    `bun:"team_a_player_1_id,notnull"`
	TeamAPlayer2ID *uuid.UUID   `bun:"team_a_player_2_id"`
	TeamBPlayer1ID uuid.UUID    `bun:"team_b_player_1_id,notnull"`
	TeamBPlayer2ID *uuid.UUID   `bun:"team_b_player_2_id"`
	Status         event.Status `bun:"status,notnull,default:'scheduled'"`
	IsForfeit      bool         `bun:"is_forfeit,notnull,default:false"`
	WinnerTeam     *string      `bun:"winner_team"`
	Stage          string       `bun:"stage,notnull,default:'group'"`
	DivisionID     string       `bun:"division_id"`
	RoundNumber    int          `bun:"round_number,notnull,default:1"`
	GroupID        *string      `bun:"group_id"`
	NextMatchID    *string      `bun:"next_match_id"`
	NextMatchSlot  string       `bun:"next_match_slot,default:'A'"`
	TeamMatchID    *uuid.UUID   `bun:"team_match_id,type:uuid"`
	RefereeID      *uuid.UUID   `bun:"referee_id,type:uuid"`
	TableNumber    *int         `bun:"table_number"`
	Pin            string       `bun:"pin,nullzero"`
	CreatedAt      time.Time    `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt      *time.Time   `bun:"updated_at,nullzero"`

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
		pinStr := pin.New()
		count, err := countRows(ctx, ExtractDB(ctx, r.db).NewSelect().
			Model((*MatchModel)(nil)).
			Where("pin = ?", pinStr).
			Where("status != ?", event.StatusFinished))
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
			Where("pin IN (?)", bun.List(batch)).Where("status != ?", event.StatusFinished).Scan(ctx, &taken)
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

// GetByID fetches a match model (without player resolution) for score updates.
func (r *MatchRepository) GetModelByID(ctx context.Context, id uuid.UUID) (*MatchModel, error) {
	m := new(MatchModel)
	if err := ExtractDB(ctx, r.db).NewSelect().Model(m).Where("id = ?", id).Scan(ctx); err != nil {
		return nil, err
	}
	return m, nil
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

// parseUUIDs parses every id, failing on the first malformed one.
func parseUUIDs(ids ...string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		u, err := uuid.Parse(id)
		if err != nil {
			return nil, err
		}
		out[i] = u
	}
	return out, nil
}

// lockKey names the match two participants play in a stage, whichever side each
// is on, so concurrent find-or-create calls for it queue up behind one another.
func lockKey(eventID, p1, p2, stage string) string {
	if p1 > p2 {
		p1, p2 = p2, p1
	}
	return "match:" + eventID + ":" + p1 + ":" + p2 + ":" + stage
}

// FindOrCreateMatch returns the match between p1 and p2 in the stage, creating
// it when missing. On PostgreSQL the check and the insert run in one
// transaction behind an advisory lock on the pair, so two simultaneous calls
// cannot both create it. (A unique index could not do this: doubles and team
// rows legitimately repeat the same first players, and old data may hold
// repeats.)
func (r *MatchRepository) FindOrCreateMatch(ctx context.Context, eventID, p1ID, p2ID, stage, matchType string) (string, error) {
	ids, err := parseUUIDs(eventID, p1ID, p2ID)
	if err != nil {
		return "", err
	}
	tUUID, p1UUID, p2UUID := ids[0], ids[1], ids[2]

	var matchID string
	err = RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		if r.db.Dialect().Name() == dialect.PG {
			if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended(?, 0))",
				lockKey(eventID, p1ID, p2ID, stage)); err != nil {
				return err
			}
		}
		id, err := r.findOrCreate(ctx, tUUID, p1UUID, p2UUID, stage, matchType)
		matchID = id
		return err
	})
	return matchID, err
}

func (r *MatchRepository) findOrCreate(ctx context.Context, tUUID, p1UUID, p2UUID uuid.UUID, stage, matchType string) (string, error) {
	db := ExtractDB(ctx, r.db)
	var existing MatchModel
	err := r.selectByParticipants(ctx, db, &existing, tUUID, p1UUID, p2UUID, stage)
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
		// One query for both teams; the smallest player_id per team wins.
		var tps []TeamPlayerModel
		if err := db.NewSelect().Model(&tps).
			Where("team_id IN (?)", bun.List([]uuid.UUID{p1UUID, p2UUID})).
			OrderExpr("player_id").Scan(ctx); err != nil {
			return "", err
		}
		first := map[uuid.UUID]uuid.UUID{}
		for _, tp := range tps {
			if _, ok := first[tp.TeamID]; !ok {
				first[tp.TeamID] = tp.PlayerID
			}
		}
		if id, ok := first[p1UUID]; ok {
			p1UUID = id
		}
		if id, ok := first[p2UUID]; ok {
			p2UUID = id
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
		Status:         event.StatusScheduled,
		Stage:          stage,
		Pin:            pin,
	}
	if _, err = db.NewInsert().Model(model).Exec(ctx); err != nil {
		return "", err
	}
	return newID.String(), nil
}
