package match

import (
	"math"
	"table-tennis-backend/internal/domain/player"
)

// Standard Elo calculation constants.
const (
	DefaultKFactor = 32.0
)

// eloDelta is the unrounded Elo change for side A: K * (actual - expected).
func eloDelta(rA, rB float64, wonMatch bool, kFactor float64) float64 {
	expectedA := 1.0 / (1.0 + math.Pow(10.0, (rB-rA)/400.0))
	actualA := 0.0
	if wonMatch {
		actualA = 1.0
	}
	return kFactor * (actualA - expectedA)
}

// StandardEloPoints calculates the rating change using the standard logistic Elo formula,
// rounded to one decimal. Suitable for any pool size (e.g. ~150 players in Nicaragua).
func StandardEloPoints(rA, rB int, wonMatch bool, kFactor float64) float64 {
	return math.Round(eloDelta(float64(rA), float64(rB), wonMatch, kFactor)*10) / 10
}

// FFTTTier represents one row in the FFTT official point table (French System).
type FFTTTier struct {
	MinGap     int
	MaxGap     int
	WinNormal  float64
	LossNormal float64
	WinUpset   float64
	LossUpset  float64
}

// ffttTable is the official FFTT bareme
var ffttTable = []FFTTTier{
	{0, 24, 6.0, -5.0, 6.0, -5.0},
	{25, 49, 5.5, -4.5, 7.0, -6.0},
	{50, 99, 5.0, -4.0, 8.0, -7.0},
	{100, 149, 4.0, -3.0, 10.0, -8.0},
	{150, 199, 3.0, -2.0, 13.0, -10.0},
	{200, 299, 2.0, -1.0, 17.0, -12.5},
	{300, 399, 1.0, -0.5, 22.0, -16.0},
	{400, 499, 0.5, 0.0, 28.0, -20.0},
	{500, -1, 0.0, 0.0, 40.0, -29.0},
}

// ffttLookup selects the correct tier for a given absolute rating gap.
func ffttLookup(gap int) FFTTTier {
	for _, t := range ffttTable {
		if gap >= t.MinGap && (t.MaxGap == -1 || gap <= t.MaxGap) {
			return t
		}
	}
	return ffttTable[len(ffttTable)-1]
}

// FFTTPoints returns the point delta using the French FFTT table system.
func FFTTPoints(rA, rB int, wonMatch bool, coeff float64) float64 {
	gap := int(math.Abs(float64(rA - rB)))
	tier := ffttLookup(gap)

	var raw float64
	higherRated := rA >= rB

	switch {
	case wonMatch && higherRated:
		raw = tier.WinNormal
	case wonMatch && !higherRated:
		raw = tier.WinUpset
	case !wonMatch && !higherRated:
		raw = tier.LossNormal
	case !wonMatch && higherRated:
		raw = tier.LossUpset
	}

	return math.Round(raw*coeff*10) / 10
}

// CalculateAndApplyElo computes and applies rating adjustments after a match.
// By default, it uses the standard internationally recognized Elo rating system (K-factor = 32),
// which is highly recommended for standard player pools like Nicaragua.
//
// The exchange is zero-sum: the whole-point change is worked out once for the
// winning side and the losing side gets exactly the opposite, so rounding can
// never mint or destroy rating points. A pair's rating is the exact (not
// truncated) average of its members, and both members move by the same amount.
func CalculateAndApplyElo(matchType string, teamA, teamB []*player.Player, winnerTeam string) {
	wonA := winnerTeam == "A"
	if !wonA && winnerTeam != "B" {
		return
	}

	// The change is rounded once, to whole points, straight from the formula.
	if matchType == "doubles" {
		if len(teamA) != 2 || len(teamB) != 2 || !validSide(teamA, 2) || !validSide(teamB, 2) {
			return
		}
		rA := (float64(teamA[0].DoublesElo) + float64(teamA[1].DoublesElo)) / 2
		rB := (float64(teamB[0].DoublesElo) + float64(teamB[1].DoublesElo)) / 2
		d := int16(math.Round(eloDelta(rA, rB, wonA, DefaultKFactor)))

		teamA[0].UpdateDoublesElo(teamA[0].DoublesElo + d)
		teamA[1].UpdateDoublesElo(teamA[1].DoublesElo + d)
		teamB[0].UpdateDoublesElo(teamB[0].DoublesElo - d)
		teamB[1].UpdateDoublesElo(teamB[1].DoublesElo - d)
		return
	}

	if !validSide(teamA, 1) || !validSide(teamB, 1) {
		return
	}
	d := int16(math.Round(eloDelta(float64(teamA[0].SinglesElo), float64(teamB[0].SinglesElo), wonA, DefaultKFactor)))
	teamA[0].UpdateSinglesElo(teamA[0].SinglesElo + d)
	teamB[0].UpdateSinglesElo(teamB[0].SinglesElo - d)
}

// validSide reports whether the side has at least n players and the first n
// are all real.
func validSide(team []*player.Player, n int) bool {
	if len(team) < n {
		return false
	}
	for _, p := range team[:n] {
		if p == nil {
			return false
		}
	}
	return true
}
