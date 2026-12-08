package event

import (
	"slices"

	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/player"
)

// Eligibility is who may enter one category of a tournament.
type Eligibility struct {
	Gender      string // "M", "F", or "" for any
	AgeCategory string // "open", "u11", ... ("" = open)
	Year        int    // season the age limit is measured in
	Doubles     bool   // places players by their doubles rating
}

// GenderAllowed reports whether a player may enter an event of the category.
// Women may play in men's events; women's events take only women.
func GenderAllowed(category, gender string) bool {
	return category != "women" || gender == "F"
}

// Players returns those of the right gender and age. With divisions given, a
// player must also fall in the Elo band of at least one of them.
func (e Eligibility) Players(players []*player.Player, divisions []*division.Division) []*player.Player {
	var out []*player.Player
	for _, p := range players {
		if e.Gender != "" && p.Gender != e.Gender {
			continue
		}
		if e.AgeCategory != "" && e.AgeCategory != "open" && !IsAgeEligible(p, e.AgeCategory, e.Year) {
			continue
		}
		if len(divisions) > 0 && !slices.ContainsFunc(divisions, func(d *division.Division) bool { return e.inBand(p, d) }) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// InDivision returns the players whose rating falls in d's Elo band.
func (e Eligibility) InDivision(players []*player.Player, d *division.Division) []*player.Player {
	var out []*player.Player
	for _, p := range players {
		if e.inBand(p, d) {
			out = append(out, p)
		}
	}
	return out
}

func (e Eligibility) inBand(p *player.Player, d *division.Division) bool {
	elo := p.DivisionEloFor(e.AgeCategory, "singles")
	if e.Doubles {
		elo = p.DoublesElo
	}
	return d.ContainsElo(elo)
}
