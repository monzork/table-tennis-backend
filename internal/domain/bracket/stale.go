package bracket

import "table-tennis-backend/internal/domain/event"

// IsStale reports whether any saved knockout match is not one of the pairings
// the division's draw now opens with. teams are the event's doubles or team
// entries: a saved side may carry a member's ID or the team's.
func IsStale(div Division, saved []event.Match, teams []*event.Team) bool {
	teamOf := make(map[string]string)
	for _, team := range teams {
		for _, p := range team.Players {
			teamOf[p.ID] = team.ID
		}
	}
	pair := func(a, b string) string {
		if id := teamOf[a]; id != "" {
			a = id
		}
		if id := teamOf[b]; id != "" {
			b = id
		}
		return min(a, b) + "|" + max(a, b)
	}

	drawn := make(map[string]bool)
	for _, kb := range div.KnockoutBrackets {
		if len(kb.Rounds) == 0 {
			continue
		}
		for _, mv := range kb.Rounds[0].Matches {
			if mv.Player1 != nil && mv.Player2 != nil && mv.Player1.Player != nil && mv.Player2.Player != nil {
				drawn[pair(mv.Player1.Player.ID, mv.Player2.Player.ID)] = true
			}
		}
	}

	for _, m := range saved {
		if len(m.TeamA) == 0 || len(m.TeamB) == 0 || !drawn[pair(m.TeamA[0].ID, m.TeamB[0].ID)] {
			return true
		}
	}
	return false
}
