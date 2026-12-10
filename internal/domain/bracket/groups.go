package bracket

import (
	"fmt"
	"math"
	"strings"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/player"
)

func buildStandings(players []*player.Player, matches []event.Match) []PlayerStanding {
	return event.BuildStandings(players, matches)
}

func buildRRMatches(t *event.Event, divID string, players []*player.Player, stage string) []Match {
	var results []Match
	bestOf := getBestOfForStage(t, stage, divID)
	for i := 0; i < len(players); i++ {
		for j := i + 1; j < len(players); j++ {
			p1 := players[i]
			p2 := players[j]
			var found *event.Match
			for k := range t.Matches {
				m := t.Matches[k]
				if m.TeamMatchID != nil {
					continue
				}
				if m.Stage != stage {
					continue
				}
				if len(m.TeamA) > 0 && len(m.TeamB) > 0 {
					if (m.TeamA[0].ID == p1.ID && m.TeamB[0].ID == p2.ID) || (m.TeamA[0].ID == p2.ID && m.TeamB[0].ID == p1.ID) {
						found = &t.Matches[k]
						break
					}
				}
			}
			results = append(results, Match{
				Player1: p1,
				Player2: p2,
				Match:   found,
				Stage:   stage,
				BestOf:  bestOf,
			})
		}
	}
	return results
}

// groupMatchDone is whether a group match needs no further play. A double
// forfeit is over too: neither side will play it, and counting it as open
// would leave the group (and so the knockout) waiting forever.
func groupMatchDone(m event.Match) bool {
	return m.Status == event.StatusFinished || m.Status == event.StatusDoubleForfeit
}

func buildGroupEliminationGroups(t *event.Event, divID string, divisionName string, players []*player.Player) ([]Group, bool) {
	// Try to load saved groups containing any players in this division first
	var divisionGroups []event.Group
	for _, g := range t.Groups {
		if strings.Contains(g.Name, "- Knockout Seeds") {
			continue
		}

		belongsToDiv := false
		prefix := divisionName + " - "
		if strings.HasPrefix(g.Name, prefix) {
			belongsToDiv = true
		} else if divisionName == "Open Bracket" && strings.HasPrefix(g.Name, "Group ") {
			belongsToDiv = true
		} else {
			for _, gp := range g.Players {
				for _, dp := range players {
					if gp.ID == dp.ID {
						belongsToDiv = true
						break
					}
				}
				if belongsToDiv {
					break
				}
			}
		}
		if belongsToDiv {
			divisionGroups = append(divisionGroups, g)
		}
	}

	if len(divisionGroups) > 0 {
		allFinished := true
		var views []Group
		for _, g := range divisionGroups {
			expectedMatches := len(g.Players) * (len(g.Players) - 1) / 2
			finished := 0
			for _, m := range t.Matches {
				if m.TeamMatchID != nil {
					continue
				}
				if m.Stage != "group" {
					continue
				}
				if len(m.TeamA) == 0 || len(m.TeamB) == 0 {
					continue
				}
				for _, p1 := range g.Players {
					for _, p2 := range g.Players {
						if p1.ID != p2.ID {
							if (m.TeamA[0].ID == p1.ID && m.TeamB[0].ID == p2.ID) || (m.TeamA[0].ID == p2.ID && m.TeamB[0].ID == p1.ID) {
								if groupMatchDone(m) {
									finished++
								}
							}
						}
					}
				}
			}
			finished = finished / 2
			isFinished := expectedMatches > 0 && finished >= expectedMatches
			if !isFinished {
				allFinished = false
			}

			displayName := g.Name
			if idx := strings.Index(g.Name, " - "); idx != -1 {
				displayName = g.Name[idx+3:]
			}

			views = append(views, Group{
				ID:        g.ID,
				Name:      displayName,
				Players:   g.Players,
				Standings: buildStandings(g.Players, t.Matches),
				Matches:   buildRRMatches(t, divID, g.Players, "group"),
				Finished:  isFinished,
			})
		}
		return views, allFinished
	}

	// Fallback to snake seeding
	numGroups := t.GroupCount
	if numGroups <= 0 {
		groupSize := 4
		numGroups = int(math.Ceil(float64(len(players)) / float64(groupSize)))
	}
	if numGroups > len(players) {
		numGroups = len(players)
	}
	if numGroups == 0 {
		return []Group{}, true
	}

	groups := make([][]*player.Player, numGroups)
	for i, p := range players {
		row := i / numGroups
		col := i % numGroups
		groupIdx := col
		if row%2 != 0 {
			groupIdx = numGroups - 1 - col
		}
		groups[groupIdx] = append(groups[groupIdx], p)
	}

	allFinished := true
	var views []Group
	for i, gp := range groups {
		expectedMatches := len(gp) * (len(gp) - 1) / 2
		finished := 0
		for _, m := range t.Matches {
			if m.TeamMatchID != nil || m.Stage != "group" {
				continue
			}
			if len(m.TeamA) == 0 || len(m.TeamB) == 0 {
				continue
			}
			for _, p1 := range gp {
				for _, p2 := range gp {
					if p1.ID != p2.ID {
						if (m.TeamA[0].ID == p1.ID && m.TeamB[0].ID == p2.ID) || (m.TeamA[0].ID == p2.ID && m.TeamB[0].ID == p1.ID) {
							if groupMatchDone(m) {
								finished++
							}
						}
					}
				}
			}
		}
		finished = finished / 2

		isFinished := expectedMatches > 0 && finished >= expectedMatches
		if !isFinished {
			allFinished = false
		}

		gv := Group{
			ID:        idgen.Generate(),
			Name:      fmt.Sprintf("Group %c", 'A'+i),
			Players:   gp,
			Standings: buildStandings(gp, t.Matches),
			Matches:   buildRRMatches(t, divID, gp, "group"),
			Finished:  isFinished,
		}
		views = append(views, gv)
	}

	return views, allFinished
}
