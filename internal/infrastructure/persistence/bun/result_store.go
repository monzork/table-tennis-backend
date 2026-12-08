package bun

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"table-tennis-backend/internal/domain/event"

	"github.com/uptrace/bun"
)

// resultStore is event.ResultStore inside one transaction.
type resultStore struct {
	tx bun.Tx
	// forfeit, when set, is saved along with the outcome of matchID.
	matchID string
	forfeit *bool
}

func matchLinks(m *MatchModel) event.MatchLinks {
	links := event.MatchLinks{ID: m.ID.String(), SideA: m.TeamAPlayer1ID.String(), SideB: m.TeamBPlayer1ID.String(), NextSlot: m.NextMatchSlot}
	if m.TeamMatchID != nil {
		links.TeamMatchID = m.TeamMatchID.String()
	}
	if m.NextMatchID != nil {
		links.NextMatchID = *m.NextMatchID
	}
	return links
}

func rubberFromModel(m MatchModel) event.Rubber {
	return event.Rubber{ID: m.ID.String(), Outcome: event.Outcome{Status: m.Status, Winner: getString(m.WinnerTeam)}}
}

// tieWins counts the rubbers won in the team tie among already loaded matches.
func tieWins(matches []MatchModel, teamMatchID string) (int, int) {
	var rubbers []event.Rubber
	for _, m := range matches {
		if m.TeamMatchID != nil && m.TeamMatchID.String() == teamMatchID {
			rubbers = append(rubbers, rubberFromModel(m))
		}
	}
	return event.RubberWins(rubbers)
}

func (s resultStore) SaveOutcome(ctx context.Context, matchID string, outcome event.Outcome) error {
	q := s.tx.NewUpdate().TableExpr("matches").Set("status = ?", outcome.Status).Set("updated_at = ?", time.Now()).Where("id = ?", matchID)
	if outcome.Winner != "" {
		q = q.Set("winner_team = ?", outcome.Winner)
	}
	if s.forfeit != nil && matchID == s.matchID {
		q = q.Set("is_forfeit = ?", *s.forfeit)
	}
	_, err := q.Exec(ctx)
	return err
}

func (s resultStore) SeatWinner(ctx context.Context, matchID, slot, playerID string) error {
	column := "team_b_player_1_id"
	if slot == "A" {
		column = "team_a_player_1_id"
	}
	_, err := s.tx.NewUpdate().TableExpr("matches").Set("? = ?", bun.Ident(column), playerID).
		Where("id = ? AND status = ?", matchID, event.StatusScheduled).Exec(ctx)
	return err
}

func (s resultStore) Rubbers(ctx context.Context, teamMatchID string) ([]event.Rubber, error) {
	var models []MatchModel
	if err := s.tx.NewSelect().Model(&models).Where("team_match_id = ?", teamMatchID).Scan(ctx); err != nil {
		return nil, err
	}
	rubbers := make([]event.Rubber, len(models))
	for i, m := range models {
		rubbers[i] = rubberFromModel(m)
	}
	return rubbers, nil
}

func (s resultStore) TeamMatch(ctx context.Context, matchID string) (*event.MatchLinks, error) {
	model := new(MatchModel)
	err := s.tx.NewSelect().Model(model).Where("id = ?", matchID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	links := matchLinks(model)
	return &links, nil
}

func (s resultStore) StandDownRubbers(ctx context.Context, teamMatchID, exceptID string) error {
	_, err := s.tx.NewUpdate().TableExpr("matches").Set("status = ?", event.StatusScheduled).
		Where("team_match_id = ? AND status = ? AND id != ?", teamMatchID, event.StatusInProgress, exceptID).Exec(ctx)
	return err
}
