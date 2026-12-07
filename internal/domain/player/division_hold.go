package player

import "strings"

// A player who moved up a division is not sent back down by the first bad
// result. None of this touches a rating: it only decides which division a
// player belongs to.

// HeldDivisionFloor is the minimum Elo of the division the player is currently
// holding on to, or 0 when their rating alone decides.
func (p *Player) HeldDivisionFloor() int16 {
	if p.DivisionFloor > 0 && (p.DivisionProtection > 0 || p.SinglesElo >= p.DivisionFloor-p.DivisionBuffer) {
		return p.DivisionFloor
	}
	return 0
}

// UsesOpenRating reports whether events of this age category are played for the
// Open rating: everything but the youth ("u..") brackets.
func UsesOpenRating(ageCategory string) bool {
	return !strings.HasPrefix(ageCategory, "u")
}

// EntryDivisionFloor is the hold an event entry is made with; youth events have
// none.
func (p *Player) EntryDivisionFloor(ageCategory string) int16 {
	if !UsesOpenRating(ageCategory) {
		return 0
	}
	return p.HeldDivisionFloor()
}

// ApplyEntryHold replaces the player's current hold with the one an entry was
// made with, so an event's divisions never move after the fact.
func (p *Player) ApplyEntryHold(floor int16) {
	p.DivisionFloor, p.DivisionProtection = floor, 0
	if floor > 0 {
		p.DivisionProtection = 1
	}
}

// DivisionElo is the value to place a player in a singles division with.
func (p *Player) DivisionElo() int16 {
	return max(p.SinglesElo, p.HeldDivisionFloor())
}

// DivisionEloFor is EloFor for choosing a division: holds apply to open
// singles only.
func (p *Player) DivisionEloFor(ageCategory, rankType string) int16 {
	if rankType != "doubles" && UsesOpenRating(ageCategory) {
		return p.DivisionElo()
	}
	return p.EloFor(ageCategory, rankType)
}

// NextDivisionHold is the hold a player carries after playing a tournament that
// took them from eloBefore to their current SinglesElo. bandMin returns the
// minimum Elo of the division a rating falls in; protected is how many
// tournaments a promotion lasts and buffer the margin allowed afterwards.
func (p *Player) NextDivisionHold(eloBefore int16, bandMin func(int16) int16, protected, buffer int16) (floor, protection int16) {
	held, protection := p.DivisionFloor, p.DivisionProtection
	if held == 0 || (protection == 0 && eloBefore < held-p.DivisionBuffer) {
		held = bandMin(eloBefore)
	}
	current := bandMin(p.SinglesElo)
	if current > held {
		return current, protected
	}
	if protection > 0 {
		if protection--; protection > 0 {
			return held, protection
		}
	}
	if p.SinglesElo >= held-buffer {
		return held, 0
	}
	return current, 0
}
