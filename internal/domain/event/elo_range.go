package event

import (
	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/player"
)

// EloRange limits who an event takes. Min and Max are inclusive and 0 means no
// limit; Gender ("M"/"F", "" = both) narrows a limited range further.
type EloRange struct {
	Min, Max int16
	Gender   string
}

// Limited reports whether the range selects by Elo at all.
func (r EloRange) Limited() bool { return r.Min > 0 || r.Max > 0 }

func (r EloRange) Validate() error {
	if r.Max > 0 && r.Min > r.Max {
		return errs.Invalid("minimum Elo %d is above maximum %d", r.Min, r.Max)
	}
	return nil
}

// Accepts reports whether p belongs in the event. An unlimited range takes
// whoever was picked by hand.
func (r EloRange) Accepts(p *player.Player) bool {
	if !r.Limited() {
		return true
	}
	return (r.Gender == "" || p.Gender == r.Gender) &&
		p.SinglesElo >= r.Min && (r.Max == 0 || p.SinglesElo <= r.Max)
}

// EloSelection is the players offered to one limited event.
type EloSelection struct {
	Range EloRange
	Pool  []*player.Player
}

// UnplacedPlayers are those offered to some selection but taken by none: they
// would silently miss the tournament.
func UnplacedPlayers(selections []EloSelection) []*player.Player {
	placed := make(map[string]bool)
	for _, s := range selections {
		for _, p := range s.Pool {
			if s.Range.Accepts(p) {
				placed[p.ID] = true
			}
		}
	}
	var out []*player.Player
	for _, s := range selections {
		for _, p := range s.Pool {
			if !placed[p.ID] {
				placed[p.ID] = true // report once
				out = append(out, p)
			}
		}
	}
	return out
}
