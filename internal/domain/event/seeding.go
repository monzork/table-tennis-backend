package event

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/player"
)

type SeedingStrategy interface {
	AssignGroups(t *Event) error
}

// OpenBracketSnakeSeeder seeds groups by Elo. Rand, when set, drives the pot
// draw so a test can reproduce it; nil draws from fresh random state.
type OpenBracketSnakeSeeder struct {
	Rand *rand.Rand
}

func (s *OpenBracketSnakeSeeder) AssignGroups(t *Event) error {
	if t.Format != "groups_elimination" && t.Format != "round_robin" && t.Format != "elimination" && t.Format != "single_division_multiple_brackets" {
		return nil
	}
	// Determine units to group (players or teams)
	var units []*player.Player
	if t.Type == "teams" || t.Type == "doubles" || t.Type == "mixed_doubles" {
		units = make([]*player.Player, len(t.Teams))
		for i, team := range t.Teams {
			avgElo := team.AverageElo(t.Type)
			units[i] = &player.Player{
				ID:         team.ID,
				FirstName:  team.Name,
				LastName:   " (Team)",
				SinglesElo: avgElo,
				DoublesElo: avgElo,
			}
		}
	} else {
		units = make([]*player.Player, len(t.Participants))
		copy(units, t.Participants)
	}

	n := len(units)
	if n == 0 {
		return nil
	}

	// Strongest first; equal ratings fall back to ID so the order (and so the
	// seeds) never depends on the input order.
	elo := func(p *player.Player) int16 {
		if t.Type == "doubles" || t.Type == "mixed_doubles" {
			return p.DoublesElo
		}
		return p.SinglesElo
	}
	sort.SliceStable(units, func(i, j int) bool {
		if ei, ej := elo(units[i]), elo(units[j]); ei != ej {
			return ei > ej
		}
		return units[i].ID < units[j].ID
	})

	if t.Format == "round_robin" {
		t.Groups = []Group{
			{
				ID:      idgen.Generate(),
				EventID: t.ID,
				Name:    "All Against All",
				Players: units, // Everyone in one single group
			},
		}
		return nil
	}

	if t.Format == "elimination" {
		t.Groups = []Group{
			{
				ID:      idgen.Generate(),
				EventID: t.ID,
				Name:    "Bracket Draw",
				Players: units,
			},
		}
		return nil
	}

	var numGroups int
	if t.GroupCount > 0 {
		numGroups = t.GroupCount
		if numGroups > n {
			numGroups = n
		}
	} else {
		// WTT standard: groups of 3 or 4.
		// Let's aim for groups of 4 if possible, otherwise 3.
		numGroups = n / 4
		if n%4 != 0 {
			numGroups++
		}
	}

	t.Groups = make([]Group, numGroups)
	for i := 0; i < numGroups; i++ {
		t.Groups[i] = Group{
			ID:      idgen.Generate(),
			EventID: t.ID,
			Name:    fmt.Sprintf("Group %c", 'A'+i),
			Players: []*player.Player{},
		}
	}

	departments := make(map[string][]string, n)
	for _, p := range units {
		departments[p.ID] = []string{p.Department}
	}
	for _, team := range t.Teams {
		departments[team.ID] = nil
		for _, p := range team.Players {
			departments[team.ID] = append(departments[team.ID], p.Department)
		}
	}

	for i, players := range drawGroups(s.rng(), units, departments, numGroups) {
		t.Groups[i].Players = players
	}

	return nil
}

func (s *OpenBracketSnakeSeeder) rng() *rand.Rand {
	if s.Rand != nil {
		return s.Rand
	}
	return rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
}

// drawAttempts bounds the search for a draw with no department clash.
const drawAttempts = 1000

// drawGroups makes an ITTF-style pot draw over units sorted strongest first:
// the top numGroups seeds head the groups in order, and every following pot of
// numGroups units is drawn at random, one per group. Units from the same
// department are kept apart, which outranks the pots: if no pot draw is
// clash-free, non-heads are swapped across pots wherever that removes a clash.
// When a clash is unavoidable (a department with more entries than there are
// groups) the draw with the fewest clashes wins; the search is bounded by
// drawAttempts, so an infeasible layout still returns its best draw.
//
// ponytail: random retries plus pairwise swaps, not a solver; swap in
// backtracking if an avoidable clash ever shows up.
func drawGroups(rng *rand.Rand, units []*player.Player, departments map[string][]string, numGroups int) [][]*player.Player {
	var best [][]*player.Player
	bestClashes := -1

	for attempt := 0; attempt < drawAttempts && bestClashes != 0; attempt++ {
		groups := make([][]*player.Player, numGroups)
		for i, head := range units[:numGroups] {
			groups[i] = []*player.Player{head}
		}

		total := 0
		for start := numGroups; start < len(units); start += numGroups {
			pot := append([]*player.Player{}, units[start:min(start+numGroups, len(units))]...)
			rng.Shuffle(len(pot), func(i, j int) { pot[i], pot[j] = pot[j], pot[i] })

			free := rng.Perm(numGroups)
			for _, p := range pot {
				pick, fewest := 0, -1
				for i, g := range free {
					if c := departmentClashes(departments, p, groups[g]); fewest < 0 || c < fewest {
						pick, fewest = i, c
					}
				}
				g := free[pick]
				groups[g] = append(groups[g], p)
				free = append(free[:pick], free[pick+1:]...)
				total += fewest
			}
		}

		// Pot draws alone get the first half of the attempts.
		if attempt >= drawAttempts/2 {
			total -= swapAwayClashes(departments, groups)
		}

		if bestClashes < 0 || total < bestClashes {
			best, bestClashes = groups, total
		}
	}
	return best
}

// swapAwayClashes keeps exchanging two non-head units between groups while
// that lowers the number of clashes, and returns how many it removed.
func swapAwayClashes(departments map[string][]string, groups [][]*player.Player) int {
	removed := 0
	for improved := true; improved; {
		improved = false
		for a := range groups {
			for b := a + 1; b < len(groups); b++ {
				for i := 1; i < len(groups[a]); i++ {
					for j := 1; j < len(groups[b]); j++ {
						x, y := groups[a][i], groups[b][j]
						before := departmentClashes(departments, x, groups[a]) - departmentClashes(departments, x, []*player.Player{x}) +
							departmentClashes(departments, y, groups[b]) - departmentClashes(departments, y, []*player.Player{y})
						groups[a][i], groups[b][j] = y, x
						after := departmentClashes(departments, y, groups[a]) - departmentClashes(departments, y, []*player.Player{y}) +
							departmentClashes(departments, x, groups[b]) - departmentClashes(departments, x, []*player.Player{x})
						if after < before {
							removed += before - after
							improved = true
						} else {
							groups[a][i], groups[b][j] = x, y
						}
					}
				}
			}
		}
	}
	return removed
}

// departmentClashes counts the department pairs p would share with a group.
// A blank department never clashes.
func departmentClashes(departments map[string][]string, p *player.Player, group []*player.Player) int {
	clashes := 0
	for _, other := range group {
		for _, a := range departments[p.ID] {
			for _, b := range departments[other.ID] {
				if a = strings.TrimSpace(a); a != "" && strings.EqualFold(a, strings.TrimSpace(b)) {
					clashes++
				}
			}
		}
	}
	return clashes
}
