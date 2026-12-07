package event

import (
	"math"

	"table-tennis-backend/internal/domain/player"
)

// OrderedAgeCategories lists every age category from youngest to oldest,
// "open" (no age limit) first.
var OrderedAgeCategories = []string{"open", "u11", "u13", "u15", "u17", "17-25", "26-30", "31-40", "41+"}

// RankedAgeCategories are the ones with a ranking of their own. The adult age
// groups play for the Open rating (see player.UsesOpenRating).
var RankedAgeCategories = OrderedAgeCategories[:5]

// ageRanges are the youngest and oldest age (season year - birth year) each
// category accepts. U-N means *under* N: U11 is 10 or younger. "open" has no
// entry (unrestricted).
var ageRanges = map[string]struct{ min, max int }{
	"u11":   {0, 10},
	"u13":   {0, 12},
	"u15":   {0, 14},
	"u17":   {0, 16},
	"17-25": {17, 25},
	"26-30": {26, 30},
	"31-40": {31, 40},
	"41+":   {41, math.MaxInt},
}

// IsAgeEligible reports whether a player born on p.Birthdate may enter an
// event in ageCategory during the given season (the event's own StartDate
// year, not real time -- so eligibility never drifts after the tournament
// is created). Age is computed ITTF-style, by birth year only:
// age = seasonYear - birthYear.
//
// "" and "open" are always eligible. Youth play-up is allowed: a youth player
// qualifies for their own bracket and every older youth one, never a younger
// one. The adult age groups only take their own ages -- e.g. a 10-year-old (U11-eligible) may also enter U13, U15,
// U17, or Open, but a 14-year-old may not enter U11 or U13.
func IsAgeEligible(p *player.Player, ageCategory string, seasonYear int) bool {
	if ageCategory == "" || ageCategory == "open" {
		return true
	}
	r, ok := ageRanges[ageCategory]
	if !ok {
		return true
	}
	age := seasonYear - p.Birthdate.Year()
	return age >= r.min && age <= r.max
}

// OwnAgeCategory returns the youngest age category p may enter in the given
// season.
func OwnAgeCategory(p *player.Player, seasonYear int) string {
	for _, c := range OrderedAgeCategories {
		if c != "open" && IsAgeEligible(p, c, seasonYear) {
			return c
		}
	}
	return ""
}
