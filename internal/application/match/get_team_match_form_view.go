package match

import (
	"context"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

type SubMatchVM struct {
	ID             string
	MatchType      string
	RoundNumber    int
	TeamAPlayer1ID string
	TeamAPlayer2ID string
	TeamBPlayer1ID string
	TeamBPlayer2ID string
	PlayerAName    string
	PlayerBName    string
	AlignmentA     string
	AlignmentB     string
	ScoreA         int
	ScoreB         int
	Status         event.Status
	WinnerTeam     string
}

type TeamMatchFormView struct {
	MatchID      string
	EventID      string
	Stage        string
	BestOf       int
	TeamA        *event.Team
	TeamB        *event.Team
	TeamFormat   string
	SubMatches   []SubMatchVM
	SquadAP1     string
	SquadAP2     string
	SquadAP3     string
	SquadBP1     string
	SquadBP2     string
	SquadBP3     string
	SquadAP4     string // corbillon: doubles player 2 (SquadAP3 is doubles player 1)
	SquadBP4     string
	Participants []*player.Player
	Pin          string
	RefereeID    string
	TableNumber  *int
	// Status is the parent team match's status (scheduled, in_progress,
	// finished, double_forfeit).
	Status event.Status
	// Swapped is true when the displayed TeamA is the parent match's side
	// B (the line-up put team B's players in the A slots), so a
	// walkover for the displayed TeamA must be recorded against side B.
	Swapped bool
}

type GetTeamMatchFormViewUseCase struct {
	matchRepo      event.MatchRepository
	tournamentRepo event.Repository
	playerRepo     player.Repository
}

func NewGetTeamMatchFormViewUseCase(matchRepo event.MatchRepository, tournamentRepo event.Repository, playerRepo player.Repository) *GetTeamMatchFormViewUseCase {
	return &GetTeamMatchFormViewUseCase{
		matchRepo:      matchRepo,
		tournamentRepo: tournamentRepo,
		playerRepo:     playerRepo,
	}
}

func (uc *GetTeamMatchFormViewUseCase) Execute(ctx context.Context, matchID, eventID, stage string) (*TeamMatchFormView, error) {
	t, err := uc.tournamentRepo.GetByID(ctx, eventID)
	if err != nil {
		return nil, err
	}

	parent, err := uc.matchRepo.GetByID(ctx, matchID)
	if err != nil {
		return nil, err
	}

	bestOf := 5
	if t != nil {
		bestOf = t.GetEffectiveStageRule(stage).BestOf
	}

	teamFormat := t.TeamFormat
	if teamFormat == "" {
		teamFormat = "olympic"
	}

	teamAPlayer1ID := teamPlayerID(parent.TeamA, 0)
	teamBPlayer1ID := teamPlayerID(parent.TeamB, 0)

	var teamA, teamB *event.Team
	for _, team := range t.Teams {
		if team.ID == teamAPlayer1ID {
			teamA = team
		} else {
			for _, p := range team.Players {
				if p.ID == teamAPlayer1ID {
					teamA = team
					break
				}
			}
		}
		if team.ID == teamBPlayer1ID {
			teamB = team
		} else {
			for _, p := range team.Players {
				if p.ID == teamBPlayer1ID {
					teamB = team
					break
				}
			}
		}
	}

	subMatches, err := uc.matchRepo.GetSubMatches(ctx, matchID)
	if err != nil {
		return nil, err
	}

	var squadAP1, squadAP2, squadAP3 string
	var squadBP1, squadBP2, squadBP3 string
	var squadAP4, squadBP4 string
	for _, sm := range subMatches {
		a1, b1 := teamPlayerID(sm.TeamA, 0), teamPlayerID(sm.TeamB, 0)
		if teamFormat == "olympic" {
			switch sm.RoundNumber {
			case 3:
				squadAP1, squadBP1 = a1, b1
			case 4:
				squadAP2, squadBP2 = a1, b1
			case 2:
				squadAP3, squadBP3 = a1, b1
			}
		} else if teamFormat == "corbillon" {
			switch sm.RoundNumber {
			case 1:
				squadAP1, squadBP1 = a1, b1
			case 2:
				squadAP2, squadBP2 = a1, b1
			case 3:
				squadAP3, squadBP3 = a1, b1
				squadAP4, squadBP4 = teamPlayerID(sm.TeamA, 1), teamPlayerID(sm.TeamB, 1)
			}
		} else {
			switch sm.RoundNumber {
			case 1:
				squadAP1, squadBP1 = a1, b1
			case 2:
				squadAP2, squadBP2 = a1, b1
			case 3:
				squadAP3, squadBP3 = a1, b1
			}
		}
	}

	isSwapped := false
	if squadAP1 != "" && teamB != nil {
		for _, p := range teamB.Players {
			if p.ID == squadAP1 {
				isSwapped = true
				break
			}
		}
		if isSwapped {
			teamA, teamB = teamB, teamA
		}
	}

	if squadAP1 == "" && teamA != nil && len(teamA.Players) > 0 {
		squadAP1 = teamA.Players[0].ID
		if len(teamA.Players) > 1 {
			squadAP2 = teamA.Players[1].ID
		}
		if len(teamA.Players) > 2 {
			squadAP3 = teamA.Players[2].ID
		}
	}
	if squadBP1 == "" && teamB != nil && len(teamB.Players) > 0 {
		squadBP1 = teamB.Players[0].ID
		if len(teamB.Players) > 1 {
			squadBP2 = teamB.Players[1].ID
		}
		if len(teamB.Players) > 2 {
			squadBP3 = teamB.Players[2].ID
		}
	}

	// Corbillon: no named doubles pair yet means the singles players (A, B) play it.
	if teamFormat == "corbillon" {
		if squadAP4 == "" {
			squadAP3 = ""
		}
		if squadBP4 == "" {
			squadBP3 = ""
		}
	}

	var subMatchVMs []SubMatchVM
	for _, sm := range subMatches {
		teamAP1Str, teamAP2Str := teamPlayerID(sm.TeamA, 0), teamPlayerID(sm.TeamA, 1)
		teamBP1Str, teamBP2Str := teamPlayerID(sm.TeamB, 0), teamPlayerID(sm.TeamB, 1)

		var pAName, pBName string
		if sm.MatchType == "doubles" {
			pAName = teamPlayerName(sm.TeamA, 0)
			if teamAP2Str != "" {
				pAName += " & " + teamPlayerName(sm.TeamA, 1)
			}
			pBName = teamPlayerName(sm.TeamB, 0)
			if teamBP2Str != "" {
				pBName += " & " + teamPlayerName(sm.TeamB, 1)
			}
		} else {
			pAName = teamPlayerName(sm.TeamA, 0)
			pBName = teamPlayerName(sm.TeamB, 0)
		}

		alignA, alignB := getSubMatchAlignments(sm.RoundNumber, teamFormat)

		subMatchVMs = append(subMatchVMs, SubMatchVM{
			ID:             sm.ID,
			MatchType:      sm.MatchType,
			RoundNumber:    sm.RoundNumber,
			TeamAPlayer1ID: teamAP1Str,
			TeamAPlayer2ID: teamAP2Str,
			TeamBPlayer1ID: teamBP1Str,
			TeamBPlayer2ID: teamBP2Str,
			PlayerAName:    pAName,
			PlayerBName:    pBName,
			AlignmentA:     alignA,
			AlignmentB:     alignB,
			ScoreA:         sm.ScoreA(),
			ScoreB:         sm.ScoreB(),
			Status:         sm.Status,
			WinnerTeam:     sm.WinnerTeam,
		})
	}

	var refereeIDStr string
	if parent.RefereeID != nil {
		refereeIDStr = *parent.RefereeID
	}

	return &TeamMatchFormView{
		MatchID:      matchID,
		EventID:      eventID,
		Stage:        stage,
		BestOf:       bestOf,
		TeamA:        teamA,
		TeamB:        teamB,
		TeamFormat:   teamFormat,
		SubMatches:   subMatchVMs,
		SquadAP1:     squadAP1,
		SquadAP2:     squadAP2,
		SquadAP3:     squadAP3,
		SquadBP1:     squadBP1,
		SquadBP2:     squadBP2,
		SquadBP3:     squadBP3,
		SquadAP4:     squadAP4,
		SquadBP4:     squadBP4,
		Participants: refereeOptions(ctx, uc.tournamentRepo, uc.playerRepo, t),
		Pin:          parent.Pin,
		RefereeID:    refereeIDStr,
		TableNumber:  parent.TableNumber,
		Status:       parent.Status,
		Swapped:      isSwapped,
	}, nil
}

func teamPlayerID(team []*player.Player, idx int) string {
	if idx >= len(team) {
		return ""
	}
	return team[idx].ID
}

func teamPlayerName(team []*player.Player, idx int) string {
	if idx >= len(team) {
		return ""
	}
	return team[idx].FullName()
}

func getSubMatchAlignments(roundNumber int, teamFormat string) (string, string) {
	if teamFormat == "" {
		teamFormat = "olympic"
	}
	if teamFormat == "olympic" {
		switch roundNumber {
		case 1:
			return "A & B", "X & Y"
		case 2:
			return "C", "Z"
		case 3:
			return "A", "X"
		case 4:
			return "B", "Y"
		case 5:
			return "C", "X"
		}
	} else if teamFormat == "corbillon" {
		switch roundNumber {
		case 1:
			return "A", "X"
		case 2:
			return "B", "Y"
		case 3:
			return "A & B", "X & Y"
		case 4:
			return "A", "Y"
		case 5:
			return "B", "X"
		}
	} else {
		switch roundNumber {
		case 1:
			return "A", "X"
		case 2:
			return "B", "Y"
		case 3:
			return "C", "Z"
		case 4:
			return "A", "Y"
		case 5:
			return "B", "X"
		}
	}
	return "", ""
}
