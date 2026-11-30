package division

// BandMin is the minimum Elo of the men's or women's division a player of that
// gender and rating falls in, or 0 when none matches.
func BandMin(divisions []*Division, gender string, elo int16) int16 {
	for _, d := range OnlyGendered(divisions) {
		if d.MatchesGender(gender) && d.ContainsElo(elo) {
			return d.MinElo
		}
	}
	return 0
}
