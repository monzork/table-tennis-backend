package tournament

import "table-tennis-backend/internal/domain/player"

// OpenSinglesStartingElo is, for everyone who played rated open singles in the
// tournament, the lowest rating they started one of those events with. The
// events' participants must carry their entry ratings.
func (t *Tournament) OpenSinglesStartingElo() map[string]int16 {
	start := make(map[string]int16)
	for _, e := range t.Events {
		if e.SkipElo || e.Type != "singles" || !player.UsesOpenRating(e.AgeCategory) {
			continue
		}
		for _, p := range e.Participants {
			if elo, ok := start[p.ID]; !ok || p.SinglesElo < elo {
				start[p.ID] = p.SinglesElo
			}
		}
	}
	return start
}
