package event

import (
	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/player"
)

type Team struct {
	ID      string
	EventID string
	Name    string
	Players []*player.Player
}

func NewTeam(id string, eventID string, name string) (*Team, error) {
	if name == "" {
		return nil, errs.Invalid("team name cannot be empty")
	}
	return &Team{
		ID:      id,
		EventID: eventID,
		Name:    name,
		Players: []*player.Player{},
	}, nil
}

func (t *Team) AverageElo(tournamentType string) int16 {
	avgElo := int16(1000)
	if len(t.Players) > 0 {
		sum := int32(0)
		for _, p := range t.Players {
			if tournamentType == "doubles" || tournamentType == "mixed_doubles" {
				sum += int32(p.DoublesElo)
			} else {
				sum += int32(p.SinglesElo)
			}
		}
		avgElo = int16(sum / int32(len(t.Players)))
	}
	return avgElo
}

// CheckTeamEntry says whether a player of this gender may join team in an event
// of this type and category. A nil team has no members yet.
func CheckTeamEntry(eventType, category string, team *Team, gender string) error {
	if team == nil || (eventType != "doubles" && eventType != "mixed_doubles") {
		return nil
	}
	if len(team.Players) >= 2 {
		return errs.Invalid("doubles teams can only have a maximum of two players")
	}
	mixed := eventType == "mixed_doubles" || category == "mixed"
	if mixed && len(team.Players) == 1 && team.Players[0].Gender == gender {
		return errs.Invalid("mixed doubles teams must consist of one male and one female player")
	}
	return nil
}
