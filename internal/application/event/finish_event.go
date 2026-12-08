package event

import (
	"context"

	"table-tennis-backend/internal/domain/errs"

	"table-tennis-backend/internal/domain/division"
	tournamentDomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

type FinishTournamentUseCase struct {
	tournamentRepo tournamentDomain.Repository
	matchRepo      tournamentDomain.MatchRepository
	playerRepo     player.Repository
	divisionRepo   division.Repository
}

func NewFinishTournamentUseCase(
	tournamentRepo tournamentDomain.Repository,
	matchRepo tournamentDomain.MatchRepository,
	playerRepo player.Repository,
	divisionRepo division.Repository,
) *FinishTournamentUseCase {
	return &FinishTournamentUseCase{
		tournamentRepo: tournamentRepo,
		matchRepo:      matchRepo,
		playerRepo:     playerRepo,
		divisionRepo:   divisionRepo,
	}
}

func (uc *FinishTournamentUseCase) Execute(ctx context.Context, tournamentID string) error {
	t, err := uc.tournamentRepo.GetByID(ctx, tournamentID)
	if err != nil {
		return err
	}
	if t.Status == "finished" {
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

	// Rate the event unless it is exempt
	changes := make(map[string]tournamentDomain.EloChange)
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

	calculator := tournamentDomain.NewMetricsCalculator()
	t.Metrics = calculator.Calculate(t, snapshots)

	// Calculate and set the event winner name
	t.WinnerName = uc.determineWinner(t)

	// Mark event as finished
	t.Status = "finished"
	return uc.tournamentRepo.Update(ctx, t)
}

func (uc *FinishTournamentUseCase) determineWinner(t *tournamentDomain.Event) string {
	if t.Format == "elimination" || t.Format == "groups_elimination" || t.Format == "double_elimination" {
		// Find the finished final match
		finalStage := "final"
		if t.Format == "double_elimination" {
			finalStage = "grand_final"
		}
		var finalMatch *tournamentDomain.Match
		for i := range t.Matches {
			m := &t.Matches[i]
			if m.Stage == finalStage && m.Status == "finished" && m.TeamMatchID == nil {
				finalMatch = m
				break
			}
		}
		if finalMatch != nil && finalMatch.WinnerTeam != "" {
			if finalMatch.WinnerTeam == "A" {
				return tournamentDomain.GetTeamDisplayName(finalMatch.TeamA, t.Type)
			} else if finalMatch.WinnerTeam == "B" {
				return tournamentDomain.GetTeamDisplayName(finalMatch.TeamB, t.Type)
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

		standings := tournamentDomain.BuildStandings(participants, t.Matches)
		if len(standings) == 0 {
			return ""
		}
		return tournamentDomain.GetTeamDisplayName([]*player.Player{standings[0].Player}, t.Type)
	}

	return ""
}

// local func deleted
