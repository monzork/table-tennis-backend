package bracket

import "table-tennis-backend/internal/domain/event"

import "strings"

// UnplayedMatch returns a knockout pairing whose two players are known but who
// have no result, or nil. Knockout matches are only stored once played, so
// counting stored matches cannot tell that a final is missing.
//
// Byes and double forfeits leave a single player and don't count. Neither does
// a consolation bracket that was never started, or the third place match.
func UnplayedMatch(b *Bracket) *BracketMatch {
	for _, d := range b.Divisions {
		for _, k := range d.KnockoutBrackets {
			if k.Tier > 0 && !k.Started {
				continue
			}
			for _, rounds := range [][]Round{k.Rounds, k.RoundsCenter} {
				for _, r := range rounds {
					if strings.Contains(r.Name, "3rd") {
						continue
					}
					for i := range r.Matches {
						m := &r.Matches[i]
						if m.Player1 == nil || m.Player1.Player == nil || m.Player2 == nil || m.Player2.Player == nil {
							continue
						}
						if m.Match == nil || (m.Match.Status != event.StatusFinished && m.Match.Status != event.StatusDoubleForfeit) {
							return m
						}
					}
				}
			}
		}
	}
	return nil
}
