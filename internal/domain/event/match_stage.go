package event

import "strings"

// IsKnockout reports whether m is a top-level bracket match, as opposed to a
// group, custom or team sub-match.
func (m Match) IsKnockout() bool {
	return m.TeamMatchID == nil && m.Stage != "" && m.Stage != "group" && !strings.HasPrefix(m.Stage, "custom")
}
