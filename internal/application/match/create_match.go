package match

import (
	"context"

	divisionDomain "table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/errs"
	event "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/player"
)

type CreateMatchUseCase struct {
	matchRepo      event.MatchRepository
	playerRepo     player.Repository
	tournamentRepo event.Repository
	divisionRepo   divisionDomain.Repository
}

func NewCreateMatchUseCase(
	matchRepo event.MatchRepository,
	players player.Repository,
	events event.Repository,
	divisions divisionDomain.Repository,
) *CreateMatchUseCase {
	return &CreateMatchUseCase{
		matchRepo:      matchRepo,
		playerRepo:     players,
		tournamentRepo: events,
		divisionRepo:   divisions,
	}
}

func (uc *CreateMatchUseCase) Execute(ctx context.Context, eventID string, matchType string, teamAPlayerIDs, teamBPlayerIDs []string, opts ...string) (*event.Match, error) {
	t, err := uc.tournamentRepo.GetByID(ctx, eventID)
	if err != nil {
		return nil, errs.NotFound("event not found")
	}

	isTeamBased := matchType == "doubles" || matchType == "teams"

	// For team-based matches, resolve team IDs to their players
	teamPlayersMap := make(map[string][]*player.Player)
	if isTeamBased {
		for _, team := range t.Teams {
			teamPlayersMap[team.ID] = team.Players
		}
	}

	var teamA []*player.Player
	if isTeamBased {
		for _, id := range teamAPlayerIDs {
			if players, ok := teamPlayersMap[id]; ok && len(players) > 0 {
				teamA = append(teamA, players...)
			} else {
				return nil, errs.NotFound("team A not found in event")
			}
		}
	} else if len(teamAPlayerIDs) > 0 {
		ps, err := uc.playerRepo.GetByIDs(ctx, teamAPlayerIDs)
		if err != nil {
			return nil, errs.NotFound("team A player not found")
		}
		teamA = append(teamA, ps...)
	}

	var teamB []*player.Player
	if isTeamBased {
		for _, id := range teamBPlayerIDs {
			if players, ok := teamPlayersMap[id]; ok && len(players) > 0 {
				teamB = append(teamB, players...)
			} else {
				return nil, errs.NotFound("team B not found in event")
			}
		}
	} else if len(teamBPlayerIDs) > 0 {
		ps, err := uc.playerRepo.GetByIDs(ctx, teamBPlayerIDs)
		if err != nil {
			return nil, errs.NotFound("team B player not found")
		}
		teamB = append(teamB, ps...)
	}

	if matchType == "" {
		matchType = "singles"
	}

	stage := "group"
	if len(opts) > 0 && opts[0] != "" {
		stage = opts[0]
	}

	// Determine division ID for this match based on player Elo
	divisionID := uc.determinePlayerDivision(ctx, t, teamA, teamB, matchType)

	m := &event.Match{
		ID:         idgen.Generate(),
		EventID:    eventID,
		MatchType:  matchType,
		TeamA:      teamA,
		TeamB:      teamB,
		Status:     event.StatusInProgress,
		Sets:       []event.MatchSet{},
		Stage:      stage,
		DivisionID: divisionID,
	}

	// Add match to event
	t.AddMatch(*m)

	// Save match via repository
	if err := uc.matchRepo.Save(ctx, m); err != nil {
		return nil, err
	}

	return m, nil
}

// determinePlayerDivision finds which division a match belongs to based on player Elo ratings.
func (uc *CreateMatchUseCase) determinePlayerDivision(ctx context.Context, t *event.Event, teamA, teamB []*player.Player, matchType string) string {
	if t.SkipElo || len(teamA) == 0 {
		return ""
	}

	// Get all divisions to check Elo ranges
	divisions, err := uc.divisionRepo.GetAll(ctx)
	if err != nil || len(divisions) == 0 {
		return ""
	}

	// Use first player's Elo for division lookup
	playerElo := teamA[0].DivisionElo()
	if matchType == "doubles" {
		playerElo = teamA[0].DoublesElo
	}

	// Find matching division by Elo range
	for _, div := range divisions {
		if div.ContainsElo(playerElo) {
			return div.ID
		}
	}

	return ""
}

// FindOrCreate returns the ID of the match the two sides already have at this
// stage, creating it (singles, doubles or teams as the event dictates) when
// there is none.
func (uc *CreateMatchUseCase) FindOrCreate(ctx context.Context, eventID, p1ID, p2ID, stage string) (string, error) {
	if existing, err := uc.matchRepo.GetMatchByParticipants(ctx, eventID, p1ID, p2ID, stage); err == nil && existing != nil {
		return existing.ID, nil
	}
	matchType := "singles"
	if t, err := uc.tournamentRepo.GetMeta(ctx, eventID); err == nil {
		matchType = t.MatchType()
	}
	m, err := uc.Execute(ctx, eventID, matchType, []string{p1ID}, []string{p2ID}, stage)
	if err != nil {
		return "", err
	}
	return m.ID, nil
}
