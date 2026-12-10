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
	if m.TeamAPlayer2ID != nil {
		links.PartnerA = m.TeamAPlayer2ID.String()
	}
	if m.TeamBPlayer2ID != nil {
		links.PartnerB = m.TeamBPlayer2ID.String()
	}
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
	} else {
		// Undecided (or never decided): no winner may linger from an earlier score.
		q = q.Set("winner_team = NULL")
	}
	if s.forfeit != nil && matchID == s.matchID {
		q = q.Set("is_forfeit = ?", *s.forfeit)
	}
	_, err := q.Exec(ctx)
	return err
}

// seatColumns are the columns of a match's side: the first player and the
// doubles partner.
func seatColumns(slot string) (player, partner string) {
	if slot == "A" {
		return "team_a_player_1_id", "team_a_player_2_id"
	}
	return "team_b_player_1_id", "team_b_player_2_id"
}

// seatOwner is who currently holds a side of a match, and whether that match
// has moved past "scheduled". found is false when the match does not exist.
func (s resultStore) seatOwner(ctx context.Context, matchID, slot string) (owner string, started, found bool, err error) {
	next := new(MatchModel)
	if err := s.tx.NewSelect().Model(next).Where("id = ?", matchID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, false, nil
		}
		return "", false, false, err
	}
	owner = next.TeamBPlayer1ID.String()
	if slot == "A" {
		owner = next.TeamAPlayer1ID.String()
	}
	return owner, next.Status != event.StatusScheduled, true, nil
}

func (s resultStore) SeatWinner(ctx context.Context, matchID, slot, playerID, partnerID string) error {
	owner, started, found, err := s.seatOwner(ctx, matchID, slot)
	if err != nil || !found {
		return err
	}
	if started {
		// A match under way keeps its players; only re-confirming the same
		// winner is harmless.
		if owner == playerID {
			return nil
		}
		return event.ErrNextMatchStarted
	}
	column, partnerColumn := seatColumns(slot)
	q := s.tx.NewUpdate().TableExpr("matches").Set("? = ?", bun.Ident(column), playerID)
	if partnerID == "" {
		q = q.Set("? = NULL", bun.Ident(partnerColumn))
	} else {
		q = q.Set("? = ?", bun.Ident(partnerColumn), partnerID)
	}
	_, err = q.Where("id = ? AND status = ?", matchID, event.StatusScheduled).Exec(ctx)
	return err
}

func (s resultStore) ReleaseSeat(ctx context.Context, matchID, slot string, players ...string) error {
	owner, started, found, err := s.seatOwner(ctx, matchID, slot)
	if err != nil || !found || !started {
		return err
	}
	for _, p := range players {
		if owner == p {
			return event.ErrNextMatchStarted
		}
	}
	return nil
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
