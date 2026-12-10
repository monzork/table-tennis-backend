package match

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/event"
)

type UpdateMatchScoreUseCase struct {
	matchRepo      event.MatchRepository
	tournamentRepo event.Repository
	// OnGroupResult, when set, runs after a group result changes so an
	// already-generated knockout can follow the new standings.
	OnGroupResult func(ctx context.Context, eventID string) error
}

func NewUpdateMatchScoreUseCase(matchRepo event.MatchRepository, tournamentRepo event.Repository) *UpdateMatchScoreUseCase {
	return &UpdateMatchScoreUseCase{
		matchRepo:      matchRepo,
		tournamentRepo: tournamentRepo,
	}
}

// SetScoreInput is one set "A-B" e.g. "11-8"
type SetScoreInput struct {
	Number int
	ScoreA int
	ScoreB int
}

// ParseSetScores parses form values like ["11-8", "11-5", "9-11"] into MatchSet slice.
func ParseSetScores(raw []string) ([]event.MatchSet, error) {
	var sets []event.MatchSet
	for i, val := range raw {
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		parts := strings.Split(val, "-")
		if len(parts) != 2 {
			return nil, errs.Invalid("invalid set score format: %q (expected 'A-B')", val)
		}
		a, errA := strconv.Atoi(strings.TrimSpace(parts[0]))
		b, errB := strconv.Atoi(strings.TrimSpace(parts[1]))
		if errA != nil || errB != nil {
			return nil, errs.Invalid("invalid set score: %q (expected whole numbers 'A-B')", val)
		}
		sets = append(sets, event.MatchSet{Number: i + 1, ScoreA: a, ScoreB: b})
	}
	return sets, nil
}

func (uc *UpdateMatchScoreUseCase) Execute(
	ctx context.Context,
	matchIDStr string,
	rawScores []string,
	tournamentIDStr string,
	stage string,
	isForfeit bool,
) error {
	sets, err := ParseSetScores(rawScores)
	if err != nil {
		return err
	}

	t, err := uc.tournamentRepo.GetMeta(ctx, tournamentIDStr)
	if err != nil {
		return errs.NotFound("event not found: %w", err)
	}

	if t.Status == event.StatusFinished {
		return errs.Invalid("cannot update score of a finished event")
	}

	stageRule := t.GetEffectiveStageRule(stage)
	// A forfeit's sets are fabricated to pick a winner, not played scores.
	if !isForfeit {
		if err := stageRule.ValidateSets(sets); err != nil {
			return err
		}
	}

	if err := uc.matchRepo.UpdateScore(ctx, matchIDStr, sets, stageRule, isForfeit); err != nil {
		return err
	}
	uc.groupResultChanged(ctx, tournamentIDStr, stage)
	return nil
}

// ExecuteWalkover records a match as won by walkover: forfeitingSide ("A"
// or "B") defaulted, so the other side wins. The winning sets are built
// here from the stage rule (PointsToWin-0 for just enough sets to clinch
// the best-of), so it works for any match -- including a team matchup
// whose rubbers were never created because a team has no players yet.
// Like any forfeit, no sets are persisted and no Elo changes.
func (uc *UpdateMatchScoreUseCase) ExecuteWalkover(
	ctx context.Context,
	matchIDStr string,
	tournamentIDStr string,
	stage string,
	forfeitingSide string,
) error {
	if forfeitingSide != "A" && forfeitingSide != "B" {
		return errs.Invalid("invalid forfeiting side %q: cannot record walkover", forfeitingSide)
	}

	t, err := uc.tournamentRepo.GetMeta(ctx, tournamentIDStr)
	if err != nil {
		return errs.NotFound("event not found: %w", err)
	}

	if t.Status == event.StatusFinished {
		return errs.Invalid("cannot update score of a finished event")
	}

	stageRule := t.GetEffectiveStageRule(stage)
	points := stageRule.PointsToWin
	if points <= 0 {
		points = 11
	}
	if stageRule.PointsMargin > points {
		points = stageRule.PointsMargin
	}
	setsToWin := stageRule.BestOf/2 + 1

	sets := make([]event.MatchSet, setsToWin)
	for i := range sets {
		sets[i] = event.MatchSet{Number: i + 1, ScoreA: points}
		if forfeitingSide == "A" {
			sets[i] = event.MatchSet{Number: i + 1, ScoreB: points}
		}
	}

	if err := uc.matchRepo.UpdateScore(ctx, matchIDStr, sets, stageRule, true); err != nil {
		return err
	}
	uc.groupResultChanged(ctx, tournamentIDStr, stage)
	return nil
}

// ExecuteDoubleForfeit records a match as a no-contest: both sides
// defaulted, so it finishes with no winner, no Elo, and no bracket
// advancement.
func (uc *UpdateMatchScoreUseCase) ExecuteDoubleForfeit(
	ctx context.Context,
	matchIDStr string,
	tournamentIDStr string,
) error {
	t, err := uc.tournamentRepo.GetMeta(ctx, tournamentIDStr)
	if err != nil {
		return errs.NotFound("event not found: %w", err)
	}

	if t.Status == event.StatusFinished {
		return errs.Invalid("cannot update score of a finished event")
	}

	if err := uc.matchRepo.DoubleForfeit(ctx, matchIDStr); err != nil {
		return err
	}
	// No stage here; the hook is a no-op while there is no knockout to redraw.
	uc.groupResultChanged(ctx, tournamentIDStr, "group")
	return nil
}

// DeclareWinner finishes a match for winner ("A" or "B") without set scores.
func (uc *UpdateMatchScoreUseCase) DeclareWinner(ctx context.Context, m *event.Match, winner string) error {
	// Anything else would finish the match and still advance side A.
	if winner != "A" && winner != "B" {
		return errs.Invalid("winner must be A or B")
	}
	if err := uc.matchRepo.FinishMatch(ctx, event.FinishMatchCommand{MatchID: m.ID, WinnerTeam: winner}); err != nil {
		return err
	}
	uc.groupResultChanged(ctx, m.EventID, m.Stage)
	return nil
}

// GroupResultChanged re-seeds a generated knockout after a group match was
// reset or otherwise changed outside the score use cases.
func (uc *UpdateMatchScoreUseCase) GroupResultChanged(ctx context.Context, eventID, stage string) {
	uc.groupResultChanged(ctx, eventID, stage)
}

// groupResultChanged is best effort: the score is already saved, so a failed
// redraw is logged rather than reported as a failed score.
func (uc *UpdateMatchScoreUseCase) groupResultChanged(ctx context.Context, eventID, stage string) {
	if uc.OnGroupResult == nil || stage != "group" {
		return
	}
	if err := uc.OnGroupResult(ctx, eventID); err != nil {
		slog.Warn("failed to resync knockout after a group result", "eventID", eventID, "error", err)
	}
}

// OccupiedTables lists the tables in use across the event's tournament, or
// across the event alone when it has no parent.
func OccupiedTables(ctx context.Context, repo event.MatchRepository, t *event.Event) []int {
	var occupied []int
	switch {
	case t == nil:
	case t.TournamentID != nil:
		occupied, _ = repo.GetOccupiedTablesByTournament(ctx, *t.TournamentID)
	default:
		occupied, _ = repo.GetOccupiedTablesByEvent(ctx, t.ID)
	}
	return occupied
}

// TableTaken reports whether another match is being played on the table.
func (uc *UpdateMatchScoreUseCase) TableTaken(ctx context.Context, eventID, matchID string, table int) bool {
	t, err := uc.tournamentRepo.GetMeta(ctx, eventID)
	if err != nil || !slices.Contains(OccupiedTables(ctx, uc.matchRepo, t), table) {
		return false
	}
	taken, err := uc.matchRepo.IsTableOccupiedByOtherMatch(ctx, matchID, table)
	return err == nil && taken
}
