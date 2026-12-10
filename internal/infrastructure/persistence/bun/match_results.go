package bun

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"time"

	"table-tennis-backend/internal/domain/event"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
)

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

	if stageRule.Outcome(sets).Winner == "" {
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

// lockModelByID loads a match inside the transaction and, on PostgreSQL, locks
// its row so two concurrent score/finish requests for the same match run one
// after the other: the second one sees the first one's result instead of both
// advancing the bracket from the same stale copy. SQLite has no row locks (and
// serializes writers anyway), so the lock is skipped there.
func (r *MatchRepository) lockModelByID(ctx context.Context, tx bun.Tx, id uuid.UUID) (*MatchModel, error) {
	m := new(MatchModel)
	q := tx.NewSelect().Model(m).Where("id = ?", id)
	if r.db.Dialect().Name() == dialect.PG {
		q = q.For("UPDATE")
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	// Rubbers of one team tie are scored independently, so locking only the
	// rubber would let two of them each read the other as unfinished and
	// leave the tie undecided. Locking the tie row too makes the second
	// rubber wait, then read the first one's committed result.
	if m.TeamMatchID != nil {
		if err := r.lockTie(ctx, tx, *m.TeamMatchID); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// lockTie locks a team tie's row (PostgreSQL only, see lockModelByID).
func (r *MatchRepository) lockTie(ctx context.Context, tx bun.Tx, tieID uuid.UUID) error {
	if r.db.Dialect().Name() != dialect.PG {
		return nil
	}
	var id uuid.UUID
	err := tx.NewSelect().Table("matches").Column("id").Where("id = ?", tieID).For("UPDATE").Scan(ctx, &id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

// guardLaterRounds refuses to change a decided knockout result when a later
// round match involving either player has already started. The bracket links
// (next_match_id) are not populated: later rounds are created from the played
// results, so the later match is found by player and creation order instead (>= because current_timestamp is per-transaction).
// Group matches and team rubbers are exempt (their ties are recomputed).
func (r *MatchRepository) guardLaterRounds(ctx context.Context, tx bun.Tx, m *MatchModel, newWinner string) error {
	if m.Stage == "group" || m.TeamMatchID != nil || m.Status != event.StatusFinished || m.WinnerTeam == nil || *m.WinnerTeam == newWinner {
		return nil
	}
	players := []uuid.UUID{m.TeamAPlayer1ID, m.TeamBPlayer1ID}
	if m.TeamAPlayer2ID != nil {
		players = append(players, *m.TeamAPlayer2ID)
	}
	if m.TeamBPlayer2ID != nil {
		players = append(players, *m.TeamBPlayer2ID)
	}
	n, err := countRows(ctx, tx.NewSelect().TableExpr("matches").
		Where("event_id = ? AND id != ? AND stage NOT IN ('group', ?) AND team_match_id IS NULL AND status != ? AND created_at >= (SELECT created_at FROM matches WHERE id = ?)",
			m.EventID, m.ID, m.Stage, event.StatusScheduled, m.ID).
		Where("(team_a_player_1_id IN (?) OR team_a_player_2_id IN (?) OR team_b_player_1_id IN (?) OR team_b_player_2_id IN (?))",
			bun.List(players), bun.List(players), bun.List(players), bun.List(players)))
	if err != nil {
		return err
	}
	if n > 0 {
		return event.ErrNextMatchStarted
	}
	return nil
}

// UpdateScore replaces all set scores and records the result they give (see
// event.RecordResult).
func (r *MatchRepository) UpdateScore(ctx context.Context, idStr string, sets []event.MatchSet, stageRule event.StageRule, isForfeit bool) error {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return err
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		m, err := r.lockModelByID(ctx, tx, id)
		if err != nil {
			return err
		}

		outcome := stageRule.Outcome(sets)
		if err := r.guardLaterRounds(ctx, tx, m, outcome.Winner); err != nil {
			return err
		}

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

		store := resultStore{tx: tx, matchID: m.ID.String(), forfeit: &isForfeit}
		return event.RecordResult(ctx, store, matchLinks(m), outcome)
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

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		m, err := r.lockModelByID(ctx, tx, id)
		if err != nil {
			return err
		}

		if _, err := tx.NewDelete().TableExpr("match_sets").Where("match_id = ?", id).Exec(ctx); err != nil {
			return err
		}

		if err := r.guardLaterRounds(ctx, tx, m, ""); err != nil {
			return err
		}
		// A dead rubber counts for neither side; the tie is re-evaluated (see
		// event.TieOutcome) so it can't be left undecidable.
		forfeit := false
		store := resultStore{tx: tx, matchID: m.ID.String(), forfeit: &forfeit}
		return event.RecordResult(ctx, store, matchLinks(m), event.Outcome{Status: event.StatusDoubleForfeit})
	})
}

// FinishMatch atomically marks a match finished, advances the winner in the bracket,
// and aggregates team-match sub-win counts — all within a single DB transaction.
func (r *MatchRepository) FinishMatch(ctx context.Context, cmd event.FinishMatchCommand) error {
	mUUID, err := uuid.Parse(cmd.MatchID)
	if err != nil {
		return err
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		mModel, err := r.lockModelByID(ctx, tx, mUUID)
		if err != nil {
			return err
		}
		return event.RecordResult(ctx, resultStore{tx: tx}, matchLinks(mModel), event.Outcome{Status: event.StatusFinished, Winner: cmd.WinnerTeam})
	})
}

// UpdateEloDeltas persists the per-match Elo points gained/lost by each
// team, for every match in one statement, computed once Elo is applied for
// the owning event (see FinishEventUseCase/RecalculateEventEloUseCase).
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

// ResetMatch reverts a match back to "scheduled", atomically: sets, winner,
// forfeit flag, Elo deltas, staged score proposal and table assignment are
// cleared, and the parent team tie is re-evaluated.
func (r *MatchRepository) ResetMatch(ctx context.Context, matchID string) error {
	mUUID, err := uuid.Parse(matchID)
	if err != nil {
		return err
	}

	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		m, err := r.lockModelByID(ctx, tx, mUUID)
		if err != nil {
			return err
		}
		if err := r.guardLaterRounds(ctx, tx, m, ""); err != nil {
			return err
		}
		if _, err := tx.NewDelete().TableExpr("match_sets").Where("match_id = ?", mUUID).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewUpdate().Model((*MatchModel)(nil)).
			Set("table_number = NULL").
			Set("elo_delta_a = NULL").
			Set("elo_delta_b = NULL").
			Set("proposed_sets = NULL").
			Set("proposed_by_player_id = NULL").
			Set("proposed_at = NULL").
			Where("id = ?", mUUID).
			Exec(ctx); err != nil {
			return err
		}
		forfeit := false
		store := resultStore{tx: tx, matchID: m.ID.String(), forfeit: &forfeit}
		return event.RecordResult(ctx, store, matchLinks(m), event.Outcome{Status: event.StatusScheduled})
	})
}
