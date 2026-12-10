package event

import (
	"fmt"
	"math"
	"sort"
	"table-tennis-backend/internal/domain/player"
)

type PlayerStanding struct {
	Rank   int
	Player *player.Player
	Played int
	Wins   int
	Losses int
	// MatchPoints is the ITTF league score: 2 for a win, 1 for a played loss,
	// 0 for a loss by walkover. Groups are ranked on it first.
	MatchPoints   int
	WinRate       float64
	WinPercentage string
	SetsWon       int
	SetsLost      int
	PointsWon     int
	PointsLost    int
}

// Match points of the ITTF league system.
const (
	pointsForWin  = 2
	pointsForLoss = 1 // a match that was played and lost
)

// matchPointsFor is what one side takes from a decided match: a walkover
// (forfeit or withdrawal) gives the winner the win and the loser nothing.
func matchPointsFor(won, walkover bool) int {
	switch {
	case won:
		return pointsForWin
	case walkover:
		return 0
	}
	return pointsForLoss
}

// BuildStandings calculates the group standings for a list of players and matches in accordance with ITTF tiebreaker rules.
//
// Players are ranked by match points (2 per win, 1 per played loss, 0 per
// walkover loss); players level on those are separated by the results among
// themselves only: match points, then set ratio, then point ratio.
func BuildStandings(players []*player.Player, matches []Match) []PlayerStanding {
	stats := make([]PlayerStanding, len(players))
	for i, p := range players {
		st := buildMatchStats(p, matches)
		played := st.wins + st.losses
		winRate := 0.0
		winPercentage := "0"
		if played > 0 {
			winRate = float64(st.wins) / float64(played)
			winPercentage = fmt.Sprintf("%.0f", winRate*100)
		}
		stats[i] = PlayerStanding{
			Player:        p,
			Played:        played,
			Wins:          st.wins,
			Losses:        st.losses,
			MatchPoints:   st.matchPoints,
			WinRate:       winRate,
			WinPercentage: winPercentage,
			SetsWon:       st.setsWon,
			SetsLost:      st.setsLost,
			PointsWon:     st.ptsWon,
			PointsLost:    st.ptsLost,
		}
	}

	// Before any group match is finished there is nothing to rank on, so keep
	// the group's stored (seeding) order — otherwise the Elo fallback in
	// ResolveITTFTies would undo every manual reorder within the group.
	anyPlayed := false
	for _, s := range stats {
		if s.Played > 0 {
			anyPlayed = true
			break
		}
	}
	if !anyPlayed {
		for i := range stats {
			stats[i].Rank = i + 1
		}
		return stats
	}

	// Group players by match points
	groups := make(map[int][]*PlayerStanding)
	var uniquePoints []int
	for idx := range stats {
		pts := stats[idx].MatchPoints
		if _, exists := groups[pts]; !exists {
			uniquePoints = append(uniquePoints, pts)
		}
		groups[pts] = append(groups[pts], &stats[idx])
	}
	sort.Slice(uniquePoints, func(i, j int) bool {
		return uniquePoints[i] > uniquePoints[j]
	})

	var sortedStandings []PlayerStanding
	for _, pts := range uniquePoints {
		resolvedGroup := ResolveITTFTies(groups[pts], matches, 0)
		for _, ps := range resolvedGroup {
			sortedStandings = append(sortedStandings, *ps)
		}
	}

	for i := range sortedStandings {
		sortedStandings[i].Rank = i + 1
	}
	return sortedStandings
}

// h2hStats is what one player did in the matches among the tied players.
type h2hStats struct {
	matchPoints       int
	setsWon, setsLost int
	ptsWon, ptsLost   int
}

// ratio is won/lost where no losses is an infinite ratio (equal to any other
// infinite ratio, so players who both lost nothing stay tied) and no play at
// all is 0.
func ratio(won, lost int) float64 {
	if lost == 0 {
		if won > 0 {
			return math.Inf(1)
		}
		return 0
	}
	return float64(won) / float64(lost)
}

func sameValue(a, b float64) bool { return a == b || math.Abs(a-b) < 1e-9 }

// ResolveITTFTies recursively resolves ties among players who are currently equal.
func ResolveITTFTies(tied []*PlayerStanding, allMatches []Match, depth int) []*PlayerStanding {
	if len(tied) <= 1 {
		return tied
	}

	var players []*player.Player
	for _, ts := range tied {
		players = append(players, ts.Player)
	}

	// Only the matches among the tied players count.
	stats := make(map[string]h2hStats, len(players))
	for _, m := range matchesBetween(players, allMatches) {
		walkover := m.IsForfeit
		var a, b string
		for _, p := range players {
			if TeamContains(m.TeamA, p.ID) {
				a = p.ID
			}
			if TeamContains(m.TeamB, p.ID) {
				b = p.ID
			}
		}
		sA, sB := stats[a], stats[b]
		sA.matchPoints += matchPointsFor(m.WinnerTeam == "A", walkover)
		sB.matchPoints += matchPointsFor(m.WinnerTeam == "B", walkover)

		scoreA, scoreB := m.ScoreA(), m.ScoreB()
		sA.setsWon += scoreA
		sA.setsLost += scoreB
		sB.setsWon += scoreB
		sB.setsLost += scoreA
		for _, set := range m.Sets {
			sA.ptsWon += set.ScoreA
			sA.ptsLost += set.ScoreB
			sB.ptsWon += set.ScoreB
			sB.ptsLost += set.ScoreA
		}
		stats[a], stats[b] = sA, sB
	}

	criteria := []func(h2hStats) float64{
		func(s h2hStats) float64 { return float64(s.matchPoints) },
		func(s h2hStats) float64 { return ratio(s.setsWon, s.setsLost) },
		func(s h2hStats) float64 { return ratio(s.ptsWon, s.ptsLost) },
	}
	for _, value := range criteria {
		type bucket struct {
			value float64
			items []*PlayerStanding
		}
		var buckets []bucket
		for _, ts := range tied {
			v := value(stats[ts.Player.ID])
			placed := false
			for i := range buckets {
				if sameValue(buckets[i].value, v) {
					buckets[i].items = append(buckets[i].items, ts)
					placed = true
					break
				}
			}
			if !placed {
				buckets = append(buckets, bucket{value: v, items: []*PlayerStanding{ts}})
			}
		}
		if len(buckets) == 1 {
			continue // everyone is level on this criterion; try the next
		}
		sort.SliceStable(buckets, func(i, j int) bool { return buckets[i].value > buckets[j].value })
		var result []*PlayerStanding
		for _, b := range buckets {
			// Those still level are separated again, by their own matches only.
			result = append(result, ResolveITTFTies(b.items, allMatches, depth+1)...)
		}
		return result
	}

	// If completely tied across everything, resolve stably by original Elo
	sort.SliceStable(tied, func(i, j int) bool {
		return tied[i].Player.SinglesElo > tied[j].Player.SinglesElo
	})

	return tied
}

// matchStats is a player's record over the group matches.
type matchStats struct {
	wins, losses, matchPoints int
	setsWon, setsLost         int
	ptsWon, ptsLost           int
}

// countsInGroup says whether a match counts towards group standings: finished
// group-stage matches between two sides with a decided winner. A finished
// match with no winner is not credited to anyone.
func countsInGroup(m Match) bool {
	return m.Status == StatusFinished && m.Stage == "group" && m.TeamMatchID == nil &&
		(m.WinnerTeam == "A" || m.WinnerTeam == "B")
}

// buildMatchStats computes a player's wins, match points, sets and points over
// the group matches. A doubles pair is identified by either member.
func buildMatchStats(p *player.Player, matches []Match) matchStats {
	var st matchStats
	for _, m := range matches {
		if !countsInGroup(m) {
			continue
		}
		isA := TeamContains(m.TeamA, p.ID)
		isB := TeamContains(m.TeamB, p.ID)
		if !isA && !isB {
			continue
		}
		won := (isA && m.WinnerTeam == "A") || (isB && m.WinnerTeam == "B")
		if won {
			st.wins++
		} else {
			st.losses++
		}
		st.matchPoints += matchPointsFor(won, m.IsForfeit)
		matchScoreA := m.ScoreA()
		matchScoreB := m.ScoreB()

		if isA {
			st.setsWon += matchScoreA
			st.setsLost += matchScoreB
		} else {
			st.setsWon += matchScoreB
			st.setsLost += matchScoreA
		}

		for _, s := range m.Sets {
			if isA {
				st.ptsWon += s.ScoreA
				st.ptsLost += s.ScoreB
			} else {
				st.ptsWon += s.ScoreB
				st.ptsLost += s.ScoreA
			}
		}
	}
	return st
}

func matchesBetween(players []*player.Player, matches []Match) []Match {
	var result []Match
	for _, m := range matches {
		if !countsInGroup(m) {
			continue
		}
		if len(m.TeamA) == 0 || len(m.TeamB) == 0 {
			continue
		}
		if sideAmong(m.TeamA, players) && sideAmong(m.TeamB, players) {
			result = append(result, m)
		}
	}
	return result
}

// sideAmong says whether any member of the side is one of players.
func sideAmong(side []*player.Player, players []*player.Player) bool {
	for _, p := range players {
		if TeamContains(side, p.ID) {
			return true
		}
	}
	return false
}
