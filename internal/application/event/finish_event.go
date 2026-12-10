package event

import (
	"context"
	"fmt"
	"strings"

	"table-tennis-backend/internal/domain/errs"

	"table-tennis-backend/internal/domain/bracket"
	"table-tennis-backend/internal/domain/division"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/domain/uow"
)

// UnplayedMatchError stops an event being finished with a knockout match still
// to play, which would leave it without a champion.
type UnplayedMatchError struct{ PlayerA, PlayerB string }

func (e *UnplayedMatchError) Error() string {
	return fmt.Sprintf("cannot finish event: %s vs %s has not been played", e.PlayerA, e.PlayerB)
}

type FinishEventUseCase struct {
	tournamentRepo eventdomain.Repository
	matchRepo      eventdomain.MatchRepository
	playerRepo     player.Repository
	divisionRepo   division.Repository
	tx             uow.TransactionManager // optional, see WithTransactions
}

// WithTransactions makes rating, saving Elo and marking the event finished one
// transaction, so a failure part-way can't leave Elo applied to an event that is
// still open.
func (uc *FinishEventUseCase) WithTransactions(tx uow.TransactionManager) *FinishEventUseCase {
	uc.tx = tx
	return uc
}

func NewFinishEventUseCase(
	tournamentRepo eventdomain.Repository,
	matchRepo eventdomain.MatchRepository,
	playerRepo player.Repository,
	divisionRepo division.Repository,
) *FinishEventUseCase {
	return &FinishEventUseCase{
		tournamentRepo: tournamentRepo,
		matchRepo:      matchRepo,
		playerRepo:     playerRepo,
		divisionRepo:   divisionRepo,
	}
}

// Execute finishes the event. With transactions wired, the whole check-rate-save
// sequence runs in one, and the event is read inside it with its row locked
// (see EventRepository.GetByID), so two concurrent finishes can't both pass
// the "already finished" check and apply Elo twice.
func (uc *FinishEventUseCase) Execute(ctx context.Context, tournamentID string) error {
	if uc.tx == nil {
		return uc.finish(ctx, tournamentID)
	}
	return uc.tx.RunInTransaction(ctx, func(ctx context.Context) error {
		return uc.finish(ctx, tournamentID)
	})
}

func (uc *FinishEventUseCase) finish(ctx context.Context, tournamentID string) error {
	t, err := uc.tournamentRepo.GetByID(ctx, tournamentID)
	if err != nil {
		return err
	}
	if t.Status == eventdomain.StatusFinished {
		return errs.Invalid("event is already finished")
	}

	// Check if all matches are finished
	unfinishedCount, err := uc.matchRepo.CountUnfinishedMatches(ctx, tournamentID)
	if err != nil {
		return err
	}
	if unfinishedCount > 0 {
		return errs.Invalid("cannot finish event: there are still matches in progress or scheduled")
	}

	// Verify enough matches have been played for the format
	finishedCount, err := uc.matchRepo.CountFinishedMatches(ctx, tournamentID)
	if err != nil {
		return err
	}

	participantCount := len(t.Participants)
	if t.Type == "doubles" || t.Type == "mixed_doubles" || t.Type == "teams" {
		participantCount = len(t.Teams)
	}

	if participantCount > 1 && finishedCount < participantCount-1 {
		return errs.Invalid("cannot finish event: not all rounds have been played")
	}

	divisions, err := uc.divisionRepo.GetAll(ctx)
	if err != nil {
		return err
	}
	if m := bracket.UnplayedMatch(bracket.BuildBracket(t, divisions, nil)); m != nil {
		return &UnplayedMatchError{
			PlayerA: strings.TrimSpace(m.Player1.Player.FirstName + " " + m.Player1.Player.LastName),
			PlayerB: strings.TrimSpace(m.Player2.Player.FirstName + " " + m.Player2.Player.LastName),
		}
	}

	return uc.rateAndFinish(ctx, t, tournamentID)
}

// rateAndFinish rates the event, saves the resulting Elo and marks it finished.
func (uc *FinishEventUseCase) rateAndFinish(ctx context.Context, t *eventdomain.Event, tournamentID string) error {
	// Rate the event unless it is exempt
	changes := make(map[string]eventdomain.EloChange)
	if !t.SkipElo {
		snapshots, err := uc.tournamentRepo.GetParticipantSnapshots(ctx, tournamentID)
		if err != nil {
			return err
		}
		changes, err = rateEvent(ctx, uc.tournamentRepo, uc.matchRepo, uc.divisionRepo, t, snapshots)
		if err != nil {
			return err
		}
	}

	snapshots, err := uc.tournamentRepo.GetParticipantSnapshots(ctx, tournamentID)
	if err != nil {
		return err
	}
	if err := persistEventElo(ctx, uc.tournamentRepo, uc.playerRepo, t, snapshots, changes); err != nil {
		return err
	}

	snapshots, err = uc.tournamentRepo.GetParticipantSnapshots(ctx, tournamentID)
	if err != nil {
		return err
	}

	calculator := eventdomain.NewMetricsCalculator()
	t.Metrics = calculator.Calculate(t, snapshots)

	// Calculate and set the event winner name
	t.WinnerName = uc.determineWinner(t)

	// Mark event as finished
	t.Status = eventdomain.StatusFinished
	return uc.tournamentRepo.Update(ctx, t)
}

func (uc *FinishEventUseCase) determineWinner(t *eventdomain.Event) string {
	if t.Format == "elimination" || t.Format == "groups_elimination" || t.Format == "double_elimination" {
		// Find the finished final match
		finalStage := "final"
		if t.Format == "double_elimination" {
			finalStage = "grand_final"
		}
		var finalMatch *eventdomain.Match
		for i := range t.Matches {
			m := &t.Matches[i]
			if m.Stage == finalStage && m.Status == eventdomain.StatusFinished && m.TeamMatchID == nil {
				finalMatch = m
				break
			}
		}
		if finalMatch != nil && finalMatch.WinnerTeam != "" {
			if finalMatch.WinnerTeam == "A" {
				return eventdomain.GetTeamDisplayName(finalMatch.TeamA, t.Type)
			} else if finalMatch.WinnerTeam == "B" {
				return eventdomain.GetTeamDisplayName(finalMatch.TeamB, t.Type)
			}
		}
	} else if t.Format == "round_robin" {
		// Calculate round robin standings with ITTF-compliant domain logic
		var participants []*player.Player
		if t.Type == "teams" || t.Type == "doubles" || t.Type == "mixed_doubles" {
			participants = make([]*player.Player, len(t.Teams))
			for i, team := range t.Teams {
				participants[i] = &player.Player{
					ID:        team.ID,
					FirstName: team.Name,
					LastName:  "",
				}
			}
		} else {
			participants = t.Participants
		}

		if len(participants) == 0 {
			return ""
		}

		standings := eventdomain.BuildStandings(participants, t.Matches)
		if len(standings) == 0 {
			return ""
		}
		return eventdomain.GetTeamDisplayName([]*player.Player{standings[0].Player}, t.Type)
	}

	return ""
}

// local func deleted
