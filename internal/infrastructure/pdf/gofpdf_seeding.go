package pdf

import (
	"table-tennis-backend/internal/domain/bracket"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

func isGroupFinished(t *event.Event, g *event.Group) bool {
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
		p1InGroup, p2InGroup := false, false
		for _, p := range g.Players {
			if m.TeamA[0].ID == p.ID {
				p1InGroup = true
			}
			if m.TeamB[0].ID == p.ID {
				p2InGroup = true
			}
		}
		if p1InGroup && p2InGroup {
			if m.Status == event.StatusFinished {
				finished++
			}
		}
	}
	return expectedMatches > 0 && finished >= expectedMatches
}

func getITTFKnockoutSeeds(t *event.Event, divID, divName string, players []*player.Player, divRRGroups []*event.Group) []*player.Player {
	passCount := t.GroupPassCount
	if passCount == 0 {
		passCount = 2
	}

	var groupsStandings []bracket.Group
	for _, g := range divRRGroups {
		var rgMatches []event.Match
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
			p1InGroup, p2InGroup := false, false
			for _, gp := range g.Players {
				if gp.ID == m.TeamA[0].ID {
					p1InGroup = true
				}
				if gp.ID == m.TeamB[0].ID {
					p2InGroup = true
				}
			}
			if p1InGroup && p2InGroup {
				rgMatches = append(rgMatches, m)
			}
		}
		st := event.BuildStandings(g.Players, rgMatches)
		groupsStandings = append(groupsStandings, bracket.Group{
			Players:   g.Players,
			Standings: st,
		})
	}

	return bracket.KnockoutSeeds(groupsStandings, passCount, t.BestExtraQualifiers, t.KnockoutFillSize)
}

// regionsBySeed maps each seed value in arrangement to a 0-based region
// index (numRegions buckets of consecutive bracket positions) -- ported
// from domain/bracket.regionsBySeed.
func regionsBySeed(arrangement []int, numRegions int) map[int]int {
	seedRegion := make(map[int]int, len(arrangement))
	if numRegions <= 0 {
		return seedRegion
	}
	regionSize := len(arrangement) / numRegions
	if regionSize <= 0 {
		regionSize = 1
	}
	for i, s := range arrangement {
		region := i / regionSize
		if region >= numRegions {
			region = numRegions - 1
		}
		seedRegion[s] = region
	}
	return seedRegion
}
