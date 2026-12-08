package bracket

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"table-tennis-backend/internal/domain/player"
)

func nextPow2(n int) int {
	p := 1
	for p < n {
		p *= 2
	}
	return p
}

// bestExtraGroups returns the indices of the groups whose next-placed player
// (the one right after the passCount automatic qualifiers, e.g. 3rd place when
// two pass) is among the `extra` best across all groups, best first. Groups can
// differ in size, so players are compared by ratios rather than totals: win
// ratio, then sets, then points. Remaining ties keep group order.
func bestExtraGroups(groups []Group, passCount, extra int) []int {
	if extra <= 0 || passCount <= 0 {
		return nil
	}
	var candidates []int
	for gi, g := range groups {
		if len(g.Standings) > passCount {
			candidates = append(candidates, gi)
		}
	}
	ratio := func(won, lost int) float64 {
		if won+lost == 0 {
			return 0
		}
		return float64(won) / float64(won+lost)
	}
	slices.SortStableFunc(candidates, func(a, b int) int {
		x, y := groups[a].Standings[passCount], groups[b].Standings[passCount]
		return cmp.Or(
			cmp.Compare(ratio(y.Wins, y.Losses), ratio(x.Wins, x.Losses)),
			cmp.Compare(ratio(y.SetsWon, y.SetsLost), ratio(x.SetsWon, x.SetsLost)),
			cmp.Compare(ratio(y.PointsWon, y.PointsLost), ratio(x.PointsWon, x.PointsLost)),
		)
	})
	return candidates[:min(extra, len(candidates))]
}

// QualifierPlaces returns how many places of every group advance automatically
// and how many best next-placed players join them. With no fillSize that is
// just the configured passCount and extra. A fillSize (16 for a round of 16)
// instead fills the bracket up to that many players: further whole places while
// they fit, then the best of the following place. It never removes automatic
// qualifiers, and spots nobody is left to take stay byes.
func QualifierPlaces(groups []Group, passCount, extra, fillSize int) (int, int) {
	if fillSize <= 0 {
		return passCount, extra
	}
	taking := func(places int) (total int) {
		for _, g := range groups {
			total += min(places, len(g.Standings))
		}
		return total
	}
	for taking(passCount+1) > taking(passCount) && taking(passCount+1) <= fillSize {
		passCount++
	}
	return passCount, max(0, fillSize-taking(passCount))
}

// KnockoutSeeds returns the main knockout bracket's players in seed order: the
// top passCount of every group plus the best next-placed players, as counted by
// QualifierPlaces.
func KnockoutSeeds(groups []Group, passCount, extra, fillSize int) []*player.Player {
	passCount, extra = QualifierPlaces(groups, passCount, extra, fillSize)
	extraGroups := bestExtraGroups(groups, passCount, extra)

	qualified := make([]Group, len(groups))
	for gi, g := range groups {
		take := passCount
		if slices.Contains(extraGroups, gi) {
			take++
		}
		qualified[gi] = g
		qualified[gi].Standings = g.Standings[:min(take, len(g.Standings))]
	}

	layers := passCount
	if len(extraGroups) > 0 {
		layers++
	}
	seeds := buildITTFKnockoutSeeds(qualified, layers, extraGroups)
	// Changes nothing unless the draw has a same-group clash.
	separateSameGroupPlayers(qualified, seeds)
	return seeds
}

// separateSameGroupPlayers swaps players until no two of a group share a
// bracket region, as ValidateSameGroupSeparation requires. The greedy placement
// alone often can't manage that with 3 or more qualifying per group, or when
// only some groups send an extra player.
// Winners only ever trade seeds with other winners, and only if moving the
// other qualifiers isn't enough.
func separateSameGroupPlayers(groups []Group, seeds []*player.Player) {
	if len(seeds) < 2 {
		return
	}
	playerGroup := make(map[string]string, len(seeds))
	for gi, g := range groups {
		for _, s := range g.Standings {
			playerGroup[s.Player.ID] = strconv.Itoa(gi)
		}
	}
	bracketSize := nextPow2(len(seeds))
	numRegions := bracketRegionCount(playerGroup, seeds, bracketSize)
	seedRegion := regionsBySeed(getSeedingArrangement(bracketSize), numRegions)

	conflicts := func() int {
		type slot struct {
			group  string
			region int
		}
		seen := make(map[slot]int, len(seeds))
		total := 0
		for i, p := range seeds {
			key := slot{playerGroup[p.ID], seedRegion[i+1]}
			total += seen[key]
			seen[key]++
		}
		return total
	}

	winners := min(len(groups), len(seeds))
	current := conflicts()
	swapWithin := func(from, to int) {
		// A swap that only keeps the count level is sometimes allowed, to get
		// off plateaus; the pass limit keeps that from cycling forever.
		for pass := 0; current > 0 && pass < 50; pass++ {
			for i := from; i < to && current > 0; i++ {
				for j := from; j < to && current > 0; j++ {
					if i == j || seedRegion[i+1] == seedRegion[j+1] {
						continue
					}
					seeds[i], seeds[j] = seeds[j], seeds[i]
					if next := conflicts(); next < current || (next == current && (pass+i+j)%7 == 0) {
						current = next
					} else {
						seeds[i], seeds[j] = seeds[j], seeds[i]
					}
				}
			}
		}
	}
	for round := 0; current > 0 && round < 5; round++ {
		swapWithin(winners, len(seeds))
		swapWithin(0, winners)
	}
}

// buildITTFKnockoutSeeds arranges advancing players per ITTF rules:
//   - Group winners occupy seeds 1..numGroups (in group order).
//   - Each subsequent layer (runners-up, 3rd-place, etc.) is placed into
//     whichever bracket region that group has used the least so far,
//     spreading a group's players across as many of the bracket's regions
//     as it has (see regionsBySeed) — ensuring same-group players cannot
//     meet before as late a round as the region count allows (the final
//     when passCount<=2 and there are only 2 regions/halves, no earlier
//     than the semifinal when passCount is 3 or 4 and there are 4
//     regions/quarters, and so on).
//
// lastLayerOrder, when set, is the order groups are placed in for the final
// layer, so the best extra qualifier gets the best open seed.
func buildITTFKnockoutSeeds(groups []Group, passCount int, lastLayerOrder []int) []*player.Player {
	numGroups := len(groups)
	if numGroups == 0 || passCount == 0 {
		return nil
	}

	totalAdvancing := 0
	for _, g := range groups {
		take := passCount
		if take > len(g.Standings) {
			take = len(g.Standings)
		}
		totalAdvancing += take
	}
	if totalAdvancing == 0 {
		return nil
	}

	bracketSize := nextPow2(totalAdvancing)
	arrangement := getSeedingArrangement(bracketSize)

	numRegions := nextPow2(passCount)
	if numRegions < 2 {
		numRegions = 2
	}
	if numRegions > bracketSize {
		numRegions = bracketSize
	}
	seedRegion := regionsBySeed(arrangement, numRegions)

	// Result slice: index i → player with seed (i+1).
	result := make([]*player.Player, totalAdvancing)

	// Layer 0: place group winners at seeds 1..numGroups.
	winnerRegion := make([]int, numGroups)
	// usedRegions[gi][r] counts how many of group gi's players have already
	// landed in region r, so later layers can prefer whichever region that
	// group hasn't used yet instead of only ever alternating between two.
	usedRegions := make([][]int, numGroups)
	for gi := range usedRegions {
		usedRegions[gi] = make([]int, numRegions)
	}
	for gi, g := range groups {
		if len(g.Standings) == 0 {
			continue
		}
		result[gi] = g.Standings[0].Player
		winnerRegion[gi] = seedRegion[gi+1]
		usedRegions[gi][winnerRegion[gi]]++
	}

	// Layers 1+: runners-up, 3rd-place, etc.
	nextSlot := numGroups // first available seed index after layer 0

	for layer := 1; layer < passCount; layer++ {
		order := make([]int, 0, numGroups)
		if layer == passCount-1 && len(lastLayerOrder) > 0 {
			order = append(order, lastLayerOrder...)
		} else {
			for gi, g := range groups {
				if layer < len(g.Standings) {
					order = append(order, gi)
				}
			}
		}
		layerSize := len(order)
		// Collect this layer's open slots, bucketed by region.
		regionSlots := make([][]int, numRegions)
		for i := nextSlot; i < nextSlot+layerSize && i < totalAdvancing; i++ {
			seedNum := i + 1
			r, ok := seedRegion[seedNum]
			if !ok {
				r = numRegions - 1
			}
			regionSlots[r] = append(regionSlots[r], i)
		}
		regionCursor := make([]int, numRegions)

		for _, gi := range order {
			p := groups[gi].Standings[layer].Player

			// Prefer whichever region this group has used the fewest times
			// so far (ties broken by region order, for determinism), among
			// regions that still have an open slot this layer.
			pref := -1
			for r := 0; r < numRegions; r++ {
				if regionCursor[r] >= len(regionSlots[r]) {
					continue
				}
				if pref == -1 || usedRegions[gi][r] < usedRegions[gi][pref] {
					pref = r
				}
			}
			if pref == -1 {
				continue // no open slot anywhere this layer (shouldn't happen)
			}
			slotIdx := regionSlots[pref][regionCursor[pref]]
			regionCursor[pref]++
			result[slotIdx] = p
			usedRegions[gi][pref]++
		}

		nextSlot += layerSize
	}

	// Compact: remove any nil gaps (shouldn't happen, but guard anyway).
	out := result[:0]
	for _, p := range result {
		if p != nil {
			out = append(out, p)
		}
	}
	return out
}

func getSeedingArrangement(size int) []int {
	rounds := int(math.Log2(float64(size)))
	if rounds == 0 {
		return []int{1}
	}
	bracket := []int{1, 2}
	for r := 2; r <= rounds; r++ {
		var newBracket []int
		sum := int(math.Pow(2, float64(r))) + 1
		for i, seed := range bracket {
			if i%2 == 0 {
				newBracket = append(newBracket, seed, sum-seed)
			} else {
				newBracket = append(newBracket, sum-seed, seed)
			}
		}
		bracket = newBracket
	}
	return bracket
}

// ValidateSameGroupSeparation checks whether a proposed seed ordering (players[0] = seed 1,
// players[1] = seed 2, …) ensures that no two players from the same source group are
// placed in the same bracket region. The number of regions matches
// bracketRegionCount(groups, players): 2 (halves) when at most 2 players advance
// from any one group, 4 (quarters) when up to 4 do, and so on — the same
// derivation buildITTFKnockoutSeeds uses when constructing the arrangement, so a
// seed order it produces always validates here.
//
// groups is the list of group-stage groups (each with its Players field).
// players is the ordered list of advancing players in the proposed seed order.
//
// Returns an error that names every conflicting pair, or nil if the arrangement is valid.
func ValidateSameGroupSeparation(groups []Group, players []*player.Player) error {
	if len(players) < 2 {
		return nil
	}

	// Build a map: player ID → group name, so we can detect same-group pairs quickly.
	playerGroup := make(map[string]string, len(players))
	for _, g := range groups {
		for _, p := range g.Players {
			playerGroup[p.ID] = g.Name
		}
	}

	bracketSize := nextPow2(len(players))
	if bracketSize < 2 {
		return nil
	}
	arrangement := getSeedingArrangement(bracketSize)

	numRegions := bracketRegionCount(playerGroup, players, bracketSize)
	seedRegion := regionsBySeed(arrangement, numRegions)

	// For each advancing player, record their proposed seed (1-indexed) and the region they'd land in.
	type entry struct {
		name   string
		seed   int
		region int
		group  string
	}
	entries := make([]entry, 0, len(players))
	for i, p := range players {
		if p == nil {
			continue
		}
		seed := i + 1
		region, ok := seedRegion[seed]
		if !ok {
			// Seeds beyond the bracket size go to the last region (they are byes).
			region = numRegions - 1
		}
		entries = append(entries, entry{
			name:   p.FirstNameWithSecond() + " " + p.LastNameWithSecond(),
			seed:   seed,
			region: region,
			group:  playerGroup[p.ID],
		})
	}

	// Detect same-group players landing in the same region.
	type regionGroup struct {
		group  string
		region int
	}
	seen := make(map[regionGroup]entry)
	var conflicts []string

	for _, e := range entries {
		if e.group == "" {
			continue // player not in any tracked group — skip
		}
		key := regionGroup{group: e.group, region: e.region}
		if prev, exists := seen[key]; exists {
			conflicts = append(conflicts,
				fmt.Sprintf("'%s' (seed %d) and '%s' (seed %d) are from the same group '%s' and are both in region %d of %d of the bracket",
					prev.name, prev.seed, e.name, e.seed, e.group, e.region+1, numRegions,
				),
			)
		} else {
			seen[key] = e
		}
	}

	if len(conflicts) > 0 {
		return fmt.Errorf(
			"ITTF rule violation: same-group players must be separated into distinct bracket regions.\n%s",
			strings.Join(conflicts, "\n"),
		)
	}
	return nil
}

// bracketRegionCount returns how many equal regions the bracket should be
// divided into so that every group's advancing players can occupy distinct
// regions: the smallest power of 2 that is >= the largest number of
// advancing players from any single group, clamped to [2, bracketSize].
// With at most 2 advancing per group this is 2 (halves, same-group players
// can only meet in the final); with 3 or 4 it's 4 (quarters, at earliest the
// semifinal); and so on. Once a group's count exceeds bracketSize, full
// separation is no longer achievable and this returns bracketSize (the
// finest regions the bracket has), so validation still checks the best
// achievable separation rather than skipping.
func bracketRegionCount(playerGroup map[string]string, players []*player.Player, bracketSize int) int {
	counts := make(map[string]int, len(playerGroup))
	maxCount := 0
	for _, p := range players {
		if p == nil {
			continue
		}
		g := playerGroup[p.ID]
		if g == "" {
			continue
		}
		counts[g]++
		if counts[g] > maxCount {
			maxCount = counts[g]
		}
	}
	regions := nextPow2(maxCount)
	if regions < 2 {
		regions = 2
	}
	if regions > bracketSize {
		regions = bracketSize
	}
	return regions
}

// regionsBySeed divides a seeding arrangement into numRegions equal,
// contiguous chunks (in arrangement order) and returns a map from seed
// number to its region index (0-indexed). Region 0 is the traditional "top
// half" when numRegions is 2; with more regions, region 0 is the first
// quarter/eighth/etc., and so on.
func regionsBySeed(arrangement []int, numRegions int) map[int]int {
	seedRegion := make(map[int]int, len(arrangement))
	if numRegions <= 0 {
		return seedRegion
	}
	regionSize := len(arrangement) / numRegions
	if regionSize <= 0 {
		regionSize = 1
	}
	for i, s := range arrangement {
		region := i / regionSize
		if region >= numRegions {
			region = numRegions - 1
		}
		seedRegion[s] = region
	}
	return seedRegion
}
