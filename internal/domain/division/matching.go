package division

// FirstForEvent is the first division of the event type whose band holds elo (MaxElo exclusive, like ContainsElo),
// ignoring the catch-all "No Division" band, or nil.
func FirstForEvent(divisions []*Division, eventType string, elo int16) *Division {
	for _, d := range divisions {
		if d.MinElo == 0 && d.MaxElo == nil {
			continue
		}
		if (d.Category == "both" || d.Category == eventType) && d.ContainsElo(elo) {
			return d
		}
	}
	return nil
}
