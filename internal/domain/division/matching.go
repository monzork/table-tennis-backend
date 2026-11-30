package division

// InRangeInclusive reports whether elo is within the band, counting MaxElo
// itself. Event views use this; ContainsElo excludes MaxElo.
func (d *Division) InRangeInclusive(elo int16) bool {
	return elo >= d.MinElo && (d.MaxElo == nil || elo <= *d.MaxElo)
}

// FirstForEvent is the first division of the event type whose band holds elo,
// ignoring the catch-all "No Division" band, or nil.
func FirstForEvent(divisions []*Division, eventType string, elo int16) *Division {
	for _, d := range divisions {
		if d.MinElo == 0 && d.MaxElo == nil {
			continue
		}
		if (d.Category == "both" || d.Category == eventType) && d.InRangeInclusive(elo) {
			return d
		}
	}
	return nil
}
