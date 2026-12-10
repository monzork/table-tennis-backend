package bracket

import (
	"fmt"
	"slices"
	"sort"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

// matchesFollowDraw reports whether the main bracket's opening matches are
// pairs of the draw seeded from players: at least one exists, every one of them
// is such a pair, and none belongs to a round bigger than that draw has.
func matchesFollowDraw(t *event.Event, divID string, players []*player.Player) bool {
	size := nextPow2(len(players))
	if size < 2 {
		return false
	}
	pairKey := func(a, b string) string { return min(a, b) + "|" + max(a, b) }
	drawn := make(map[string]bool, size/2)
	arrangement := getSeedingArrangement(size)
	for i := 0; i+1 < len(arrangement); i += 2 {
		a, b := arrangement[i]-1, arrangement[i+1]-1
		if a < len(players) && b < len(players) {
			drawn[pairKey(players[a].ID, players[b].ID)] = true
		}
	}

	opening := stageNameForCount(size/2, 0)
	stages := eliminationStageOrder(0)
	found := false
	for _, m := range t.Matches {
		at := slices.Index(stages, m.Stage)
		if m.DivisionID != divID || m.TeamMatchID != nil || at < 0 || len(m.TeamA) == 0 || len(m.TeamB) == 0 {
			continue
		}
		if at < slices.Index(stages, opening) {
			return false
		}
		if m.Stage == opening {
			if !drawn[pairKey(m.TeamA[0].ID, m.TeamB[0].ID)] {
				return false
			}
			found = true
		}
	}
	return found
}

type bracketPair struct {
	P1 *MatchSlot
	P2 *MatchSlot
}

// eliminationStageOrder lists knockout stage names from the earliest round
// to the final, prefixed per tier the same way buildBracketRounds computes
// stageNameCurrent below.
func eliminationStageOrder(tier int) []string {
	stages := []string{"r128", "r64", "r32", "r16", "quarterfinal", "semifinal", "final"}
	if tier <= 0 {
		return stages
	}
	prefixed := make([]string, len(stages))
	for i, s := range stages {
		prefixed[i] = fmt.Sprintf("tier%d_%s", tier, s)
	}
	return prefixed
}

// matchesAtStage returns every real (non-team-sub-match) match at the given
// stage, in t.Matches order, regardless of DivisionID. DivisionID has been
// observed to be unreliable in practice -- unset on real matches from
// events scoped to one division with no per-match tagging at all, wrongly
// set to a stale/legacy division on a defaulting player's forfeited
// matches while sibling matches in the same group carry none, and even
// inconsistent *within a single bracket* (e.g. round 1 correctly tagged
// but every later round left blank because they were created through a
// different path). Callers that need to scope to one division's real
// roster should filter by player identity via matchesAtStageForRoster
// instead.
func matchesAtStage(t *event.Event, stage string) []*event.Match {
	var out []*event.Match
	for i := range t.Matches {
		m := &t.Matches[i]
		if m.TeamMatchID != nil || m.Stage != stage {
			continue
		}
		if len(m.TeamA) == 0 || len(m.TeamB) == 0 {
			continue
		}
		out = append(out, m)
	}
	return out
}

// matchesAtStageForRoster is matchesAtStage further restricted to matches
// whose both sides are members of roster -- used where DivisionID can't be
// trusted (see matchesAtStage) but the candidate still needs scoping to
// avoid picking up a different division's match at the same generic stage
// name (e.g. detecting round-1 or a real bye for the wrong division).
func matchesAtStageForRoster(t *event.Event, stage string, roster map[string]bool) []*event.Match {
	var out []*event.Match
	for _, m := range matchesAtStage(t, stage) {
		if roster[m.TeamA[0].ID] && roster[m.TeamB[0].ID] {
			out = append(out, m)
		}
	}
	return out
}

// stageNameForCount maps a round's pair count to its stage name, the same
// convention buildBracketRounds's stageNameCurrent uses (8 pairs = r16, 4 =
// quarterfinal, 2 = semifinal, 1 = final, 16 = r32, 32 = r64, 64 = r128; any
// larger round is named rN after its player count so it never collides).
func stageNameForCount(pairCount, tier int) string {
	name := fmt.Sprintf("r%d", max(pairCount, 16)*2)
	switch pairCount {
	case 8:
		name = "r16"
	case 4:
		name = "quarterfinal"
	case 2:
		name = "semifinal"
	case 1:
		name = "final"
	}
	if tier > 0 {
		name = fmt.Sprintf("tier%d_%s", tier, name)
	}
	return name
}

// groupSlotsByRealMatches groups a round's resolved winner slots two-at-a-
// time using the next round's actual recorded matches, instead of pairing
// them by position -- position reflects a hypothetical/recomputed seeding
// that can silently diverge from what was actually drawn/played (see
// firstRoundPairsFromRealMatches), which would otherwise make the *next*
// round's "does a real match exist" lookup fail for correctly-resolved
// winners. Slots with no resolvable player, or no matching next-round
// match, are paired sequentially among themselves in their given order as a
// fallback for a round not yet played/drawn.
func groupSlotsByRealMatches(slots []*MatchSlot, nextMatches []*event.Match) []bracketPair {
	idxByPlayer := make(map[string]int, len(slots))
	for i, s := range slots {
		if s != nil && s.Player != nil {
			if _, exists := idxByPlayer[s.Player.ID]; !exists {
				idxByPlayer[s.Player.ID] = i
			}
		}
	}

	// Each pair is tracked alongside the lower of its two slot indices as a
	// tie-break for the sort below: nextMatches (the real matches actually
	// recorded for the next stage) arrives in arbitrary DB order, and a
	// pair built from it can combine non-adjacent slots (e.g. slot 0's
	// winner actually played slot 3's, not slot 1's).
	type indexedPair struct {
		pair   bracketPair
		minIdx int
	}
	used := make([]bool, len(slots))
	indexed := make([]indexedPair, 0, (len(slots)+1)/2)
	for _, m := range nextMatches {
		idxA, okA := idxByPlayer[m.TeamA[0].ID]
		idxB, okB := idxByPlayer[m.TeamB[0].ID]
		if !okA || !okB || idxA == idxB || used[idxA] || used[idxB] {
			continue
		}
		used[idxA], used[idxB] = true, true
		minIdx := idxA
		if idxB < minIdx {
			minIdx = idxB
		}
		indexed = append(indexed, indexedPair{pair: bracketPair{P1: slots[idxA], P2: slots[idxB]}, minIdx: minIdx})
	}

	var leftover []*MatchSlot
	var leftoverIdx []int
	for i, s := range slots {
		if !used[i] {
			leftover = append(leftover, s)
			leftoverIdx = append(leftoverIdx, i)
		}
	}
	for i := 0; i < len(leftover); i += 2 {
		var p2 *MatchSlot
		if i+1 < len(leftover) {
			p2 = leftover[i+1]
		}
		indexed = append(indexed, indexedPair{pair: bracketPair{P1: leftover[i], P2: p2}, minIdx: leftoverIdx[i]})
	}

	// Primary key: BracketPos, which restores true bracket-tree adjacency
	// regardless of arrival order (see MatchSlot.BracketPos) -- this is
	// what fixes a pair actually combining non-adjacent quarters/halves.
	// Secondary key: minIdx, a fallback for slots with no (or tied)
	// BracketPos that keeps the prior top-to-bottom rendering order.
	sort.SliceStable(indexed, func(i, j int) bool {
		bi, bj := pairBracketPos(indexed[i].pair), pairBracketPos(indexed[j].pair)
		if bi != bj {
			return bi < bj
		}
		return indexed[i].minIdx < indexed[j].minIdx
	})

	pairs := make([]bracketPair, len(indexed))
	for i, ip := range indexed {
		pairs[i] = ip.pair
	}
	return pairs
}

// pairBracketPos returns pr's lower BracketPos, or a large sentinel when
// neither slot has a resolved player, so ties fall back to minIdx instead
// of being reshuffled.
func pairBracketPos(pr bracketPair) int {
	const unresolved = 1 << 30
	a, b := unresolved, unresolved
	if pr.P1 != nil && pr.P1.Player != nil {
		a = pr.P1.BracketPos
	}
	if pr.P2 != nil && pr.P2.Player != nil {
		b = pr.P2.BracketPos
	}
	if a < b {
		return a
	}
	return b
}

// sortPairsByBracketPos restores true bracket-tree adjacency order across
// pairs gathered from real match data in arbitrary (DB row) order, so a
// later round with no real match yet can safely pair consecutive array
// entries and land on the correct (adjacent) opponent instead of
// cross-wiring non-adjacent quarters/halves.
func sortPairsByBracketPos(pairs []bracketPair) {
	sort.SliceStable(pairs, func(i, j int) bool {
		return pairBracketPos(pairs[i]) < pairBracketPos(pairs[j])
	})
}

// firstRoundPairsFromRealMatches reconstructs round 1's pairing directly
// from recorded matches instead of a hypothetical seeded arrangement, for a
// division whose knockout bracket has actually started/finished but has no
// saved "Bracket Draw"/"Knockout Seeds" group to read the original seed
// order from (e.g. groups_elimination re-seeded from group standings, whose
// *current* recomputation via GroupPassCount/standings can diverge from
// whatever seeding was actually used at draw time -- ties broken
// differently, GroupPassCount changed since, a later score correction,
// etc). A seeded-arrangement pairing that doesn't match reality makes every
// later round's "does a real match exist between these two players" lookup
// fail, so the whole bracket beyond round 1 renders as unresolved/BYE even
// though it's fully played with a real champion.
//
// Returns nil (caller falls back to the projected/preview pairing) when
// there's no real match yet for this division/tier at any elimination
// stage -- nothing has actually been drawn/played, so a preview is exactly
// what should be shown.
func firstRoundPairsFromRealMatches(t *event.Event, divID string, tier int, players []*player.Player) []bracketPair {
	stages := eliminationStageOrder(tier)

	roster := make(map[string]bool, len(players))
	for _, p := range players {
		if p != nil {
			roster[p.ID] = true
		}
	}

	firstIdx := -1
	var firstStageMatches []*event.Match
	for i, stage := range stages {
		if ms := matchesAtStageForRoster(t, stage, roster); len(ms) > 0 {
			firstIdx, firstStageMatches = i, ms
			break
		}
	}
	if firstStageMatches == nil {
		return nil
	}

	seedOf := make(map[string]int, len(players))
	for i, p := range players {
		if p != nil {
			seedOf[p.ID] = i + 1
		}
	}

	// posOfSeed maps a seed to its 0-based leaf position in the canonical
	// arrangement, so real-match providers can be given a true BracketPos
	// even though they're discovered in arbitrary DB order (see
	// MatchSlot.BracketPos / sortPairsByBracketPos).
	arrangementSize := nextPow2(len(players))
	if arrangementSize < 2 {
		arrangementSize = 2
	}
	posOfSeed := make(map[int]int, arrangementSize)
	for i, seed := range getSeedingArrangement(arrangementSize) {
		posOfSeed[seed] = i
	}
	bracketPosFor := func(playerID string, fallbackIdx int) int {
		if seed, ok := seedOf[playerID]; ok {
			if pos, ok2 := posOfSeed[seed]; ok2 {
				return pos
			}
		}
		return arrangementSize + fallbackIdx
	}

	minSeed := func(m *event.Match) int {
		a, b := seedOf[m.TeamA[0].ID], seedOf[m.TeamB[0].ID]
		if a == 0 {
			a = len(players) + 1
		}
		if b == 0 {
			b = len(players) + 1
		}
		if a < b {
			return a
		}
		return b
	}
	sort.SliceStable(firstStageMatches, func(i, j int) bool {
		si, sj := minSeed(firstStageMatches[i]), minSeed(firstStageMatches[j])
		if si != sj {
			return si < sj
		}
		return firstStageMatches[i].ID < firstStageMatches[j].ID
	})

	// Each "provider" is one round-1 slot that will resolve to a single
	// winner feeding round 2: either a real round-1 pair, or a solo bye
	// (a player who skipped round 1 entirely -- e.g. an odd round-1 match
	// count for this division). idxByPlayer maps every player who has a
	// provider to that provider's index, for the round-2-based grouping
	// below.
	providers := make([]bracketPair, 0, len(firstStageMatches))
	idxByPlayer := make(map[string]int, len(firstStageMatches)*2)
	for _, m := range firstStageMatches {
		// A stale/duplicate match row (bad DivisionID tagging, forfeit
		// correction leftovers, etc.) can feature a player who already has a
		// provider from an earlier row in this loop. Without this guard
		// they'd get a second, independent provider slot, which later
		// resolves to the same player "winning" two sibling bracket matches.
		if _, ok := idxByPlayer[m.TeamA[0].ID]; ok {
			continue
		}
		if _, ok := idxByPlayer[m.TeamB[0].ID]; ok {
			continue
		}
		idx := len(providers)
		providers = append(providers, bracketPair{
			P1: &MatchSlot{Seed: seedOf[m.TeamA[0].ID], Player: m.TeamA[0], BracketPos: bracketPosFor(m.TeamA[0].ID, idx*2)},
			P2: &MatchSlot{Seed: seedOf[m.TeamB[0].ID], Player: m.TeamB[0], BracketPos: bracketPosFor(m.TeamB[0].ID, idx*2+1)},
		})
		idxByPlayer[m.TeamA[0].ID] = idx
		idxByPlayer[m.TeamB[0].ID] = idx
	}
	var nextStageMatches []*event.Match
	if firstIdx+1 < len(stages) {
		nextStageMatches = matchesAtStageForRoster(t, stages[firstIdx+1], roster)
		for _, m := range nextStageMatches {
			for _, side := range [2]*player.Player{m.TeamA[0], m.TeamB[0]} {
				if _, ok := idxByPlayer[side.ID]; !ok {
					idxByPlayer[side.ID] = len(providers)
					providers = append(providers, bracketPair{P1: &MatchSlot{Seed: seedOf[side.ID], Player: side, BracketPos: bracketPosFor(side.ID, len(providers))}})
				}
			}
		}
	}

	// A bye leaves no match behind until its holder plays round 2, so give
	// every other player who skipped round 1 a slot of their own -- otherwise
	// they vanish as soon as round 1 is created and the whole bracket shrinks.
	// Only when the matches found really are round 1 of a bracket this size.
	if stages[firstIdx] == stageNameForCount(arrangementSize/2, tier) {
		// Knockout-only draws record matches one at a time, so a seeded pairing
		// that hasn't been played yet is still a pairing, not two byes.
		if t.Format != "groups_elimination" {
			arrangement := getSeedingArrangement(arrangementSize)
			for i := 0; i+1 < len(arrangement); i += 2 {
				a, b := arrangement[i]-1, arrangement[i+1]-1
				if a >= len(players) || b >= len(players) || players[a] == nil || players[b] == nil {
					continue
				}
				_, hasA := idxByPlayer[players[a].ID]
				_, hasB := idxByPlayer[players[b].ID]
				if hasA || hasB {
					continue
				}
				idxByPlayer[players[a].ID], idxByPlayer[players[b].ID] = len(providers), len(providers)
				providers = append(providers, bracketPair{
					P1: &MatchSlot{Seed: a + 1, Player: players[a], BracketPos: i},
					P2: &MatchSlot{Seed: b + 1, Player: players[b], BracketPos: i + 1},
				})
			}
		}
		for _, p := range players {
			if len(providers) >= arrangementSize/2 {
				break
			}
			if p == nil {
				continue
			}
			if _, ok := idxByPlayer[p.ID]; !ok {
				idxByPlayer[p.ID] = len(providers)
				bye := &MatchSlot{Seed: seedOf[p.ID], Player: p, BracketPos: bracketPosFor(p.ID, len(providers))}
				if bye.BracketPos%2 == 0 {
					providers = append(providers, bracketPair{P1: bye})
				} else {
					providers = append(providers, bracketPair{P2: bye})
				}
			}
		}
	}

	// Group providers two-at-a-time by round 2's real matches -- whichever
	// two providers actually played each other next, per the recorded
	// data, rather than by position -- since a bye's actual round-2
	// opponent isn't necessarily adjacent in providers/minSeed order.
	used := make([]bool, len(providers))
	pairs := make([]bracketPair, 0, len(providers))
	for _, m := range nextStageMatches {
		idxA, okA := idxByPlayer[m.TeamA[0].ID]
		idxB, okB := idxByPlayer[m.TeamB[0].ID]
		if !okA || !okB || idxA == idxB || used[idxA] || used[idxB] {
			continue
		}
		used[idxA], used[idxB] = true, true
		pairs = append(pairs, providers[idxA], providers[idxB])
	}
	// Providers with no (yet-played) round-2 match -- round 2 hasn't
	// happened yet for them -- fall back to sequential minSeed-order
	// pairing among themselves, same as when there's no round-2 data at
	// all.
	for i, pr := range providers {
		if !used[i] {
			pairs = append(pairs, pr)
		}
	}
	if len(pairs) > 1 && len(pairs)%2 != 0 {
		// Defensive: should be unreachable (an odd leftover count would
		// mean a player has no recorded opponent anywhere), but pad
		// rather than let the adjacent-pair indexing in the caller panic.
		pairs = append(pairs, bracketPair{})
	}

	sortPairsByBracketPos(pairs)
	return pairs
}
