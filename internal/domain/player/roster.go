package player

import "sort"

// Roster is one gender's players, strongest singles rating first.
type Roster struct {
	Gender  string // "M" or "F"
	Entries []RosterEntry
}

// RosterEntry is a player and their place; equal ratings share a place.
type RosterEntry struct {
	Rank   int
	Player *Player
}

// RosterExporter renders rosters as a downloadable document.
type RosterExporter interface {
	Export(rosters []Roster) ([]byte, error)
}

// Rosters splits players into a men's and a women's roster.
func Rosters(players []*Player) []Roster {
	out := []Roster{{Gender: "M"}, {Gender: "F"}}
	for i := range out {
		var list []*Player
		for _, p := range players {
			if p.Gender == out[i].Gender {
				list = append(list, p)
			}
		}
		sort.SliceStable(list, func(a, b int) bool {
			if list[a].SinglesElo != list[b].SinglesElo {
				return list[a].SinglesElo > list[b].SinglesElo
			}
			return list[a].FirstName+list[a].LastName < list[b].FirstName+list[b].LastName
		})
		for n, p := range list {
			rank := n + 1
			if n > 0 && p.SinglesElo == list[n-1].SinglesElo {
				rank = out[i].Entries[n-1].Rank
			}
			out[i].Entries = append(out[i].Entries, RosterEntry{Rank: rank, Player: p})
		}
	}
	return out
}
