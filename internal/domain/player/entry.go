package player

// UseEntryRatings shows p with the ratings held when they entered an event, so
// that its seeding and divisions stay as drawn while their rating moves on. A
// nil rating was never recorded and leaves the current one.
func (p *Player) UseEntryRatings(singles, doubles *int16) {
	if singles != nil {
		p.SinglesElo = *singles
	}
	if doubles != nil {
		p.DoublesElo = *doubles
	}
}
