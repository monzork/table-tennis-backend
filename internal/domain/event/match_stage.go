package event

import "strings"

// IsKnockout reports whether m is a top-level bracket match, as opposed to a
// group, custom or team sub-match.
func (m Match) IsKnockout() bool {
	return m.TeamMatchID == nil && m.Stage != "" && m.Stage != "group" && !strings.HasPrefix(m.Stage, "custom")
}

// IsTeamTie reports whether m is a team matchup, scored by its rubbers rather
// than by points of its own.
func (m Match) IsTeamTie() bool {
	return m.MatchType == "teams" && m.TeamMatchID == nil
}

// GroupStageFinished reports whether there are group matches and all are played.
// Rubbers of a team tie do not count; the tie does.
func GroupStageFinished(matches []Match) bool {
	found := false
	for _, m := range matches {
		if m.Stage != "group" || m.TeamMatchID != nil {
			continue
		}
		if m.Status != StatusFinished {
			return false
		}
		found = true
	}
	return found
}

// PlaysAsTeams reports whether an event of this type is contested by teams or
// pairs rather than by single players.
func PlaysAsTeams(eventType string) bool {
	return eventType == "doubles" || eventType == "mixed_doubles" || eventType == "teams"
}
