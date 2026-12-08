package pdf

import (
	"fmt"
	"math"
	"sort"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

type pdfMatchSlot struct {
	Seed   int
	Player *player.Player
	// BracketPos is the slot's 0-based leaf position in the canonical
	// seeding arrangement (getSeedingArrangement) at the bracket's initial
	// size -- see domain/bracket.MatchSlot.BracketPos. Sorting a round's
	// pairs by ascending BracketPos recovers true bracket-tree adjacency
	// independent of the arbitrary order real match rows come back from the
	// DB in.
	BracketPos int
}

// bracketSlotText labels one side of a bracket box. No slot is a bye; a slot
// with no player yet is waiting on an earlier match.
func bracketSlotText(sp *pdfMatchSlot, lang string, name func(*player.Player) string) string {
	switch {
	case sp == nil:
		return "BYE"
	case sp.Player == nil:
		return L(lang, "TBD")
	}
	return name(sp.Player)
}

type pdfBracketMatchView struct {
	Player1 *pdfMatchSlot
	Player2 *pdfMatchSlot
	Match   *event.Match
	Stage   string
	BestOf  int
}

type pdfRoundView struct {
	Name    string
	Matches []pdfBracketMatchView
	// NextIndex[j] is the index into the NEXT round's Matches that this
	// round's match j structurally feeds into. It is NOT always j/2:
	// groupPdfSlotsByRealMatches pairs winners by which real next-stage
	// match they actually played, which can pair non-adjacent slots (e.g.
	// the winner of match 0 and the winner of match 3), so the geometry
	// that draws connector lines and centers boxes must follow this
	// mapping rather than assume positional adjacency.
	NextIndex []int
}

func nextPow2(n int) int {
	if n <= 1 {
		return 1
	}
	p := 1
	for p < n {
		p *= 2
	}
	return p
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

type pdfBracketPair struct {
	P1 *pdfMatchSlot
	P2 *pdfMatchSlot
}

// pdfEliminationStageOrder lists knockout stage names from the earliest
// round to the final. The PDF report never renders tiered/losers brackets,
// so unlike its domain/bracket counterpart this has no tier prefix.
func pdfEliminationStageOrder() []string {
	return []string{"r32", "r16", "quarterfinal", "semifinal", "final"}
}

// matchesAtPdfStage returns every real (non-team-sub-match) match at the
// given stage, in t.Matches order, regardless of DivisionID -- see
// domain/bracket.matchesAtStage for why DivisionID can't be trusted here.
// Callers that need to scope to one division's real roster should filter
// by player identity via matchesAtPdfStageForRoster instead.
func matchesAtPdfStage(t *event.Event, stage string) []*event.Match {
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

// matchesAtPdfStageForRoster is matchesAtPdfStage further restricted to
// matches whose both sides are members of roster -- see
// domain/bracket.matchesAtStageForRoster.
func matchesAtPdfStageForRoster(t *event.Event, stage string, roster map[string]bool) []*event.Match {
	var out []*event.Match
	for _, m := range matchesAtPdfStage(t, stage) {
		if roster[m.TeamA[0].ID] && roster[m.TeamB[0].ID] {
			out = append(out, m)
		}
	}
	return out
}

// pdfStageNameForCount maps a round's pair count to its stage name, the same
// convention buildPdfBracketRounds's stageNameCurrent uses.
func pdfStageNameForCount(pairCount int) string {
	switch pairCount {
	case 8:
		return "r16"
	case 4:
		return "quarterfinal"
	case 2:
		return "semifinal"
	case 1:
		return "final"
	default:
		return "r32"
	}
}

// groupPdfSlotsByRealMatches groups a round's resolved winner slots two-at-
// a-time using the next round's actual recorded matches, instead of pairing
// them by position -- see domain/bracket.groupSlotsByRealMatches for why.
// The returned parentIndex is parallel to slots: parentIndex[i] is the index
// into the returned pairs slice that slots[i] ended up in. Because pairing
// follows real results rather than position, a pair can combine two
// non-adjacent slots (e.g. slots[0] actually played slots[3]) -- callers
// that draw bracket geometry must use parentIndex rather than assume
// slots[2*j]/slots[2*j+1] feed pairs[j].
func groupPdfSlotsByRealMatches(slots []*pdfMatchSlot, nextMatches []*event.Match) (pairs []pdfBracketPair, parentIndex []int) {
	idxByPlayer := make(map[string]int, len(slots))
	for i, s := range slots {
		if s != nil && s.Player != nil {
			if _, exists := idxByPlayer[s.Player.ID]; !exists {
				idxByPlayer[s.Player.ID] = i
			}
		}
	}

	// Each pair is tracked alongside the lower of its two slot indices (as a
	// tie-break for the sort below) and which slot indices it consumed (so
	// parentIndex can be rebuilt from the pair's post-sort position).
	type pdfIndexedPair struct {
		pair     pdfBracketPair
		minIdx   int
		slotIdxs []int
	}
	used := make([]bool, len(slots))
	var indexed []pdfIndexedPair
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
		indexed = append(indexed, pdfIndexedPair{
			pair:     pdfBracketPair{P1: slots[idxA], P2: slots[idxB]},
			minIdx:   minIdx,
			slotIdxs: []int{idxA, idxB},
		})
	}

	var leftover []int
	for i := range slots {
		if !used[i] {
			leftover = append(leftover, i)
		}
	}
	for i := 0; i < len(leftover); i += 2 {
		idxA := leftover[i]
		var p2 *pdfMatchSlot
		slotIdxs := []int{idxA}
		if i+1 < len(leftover) {
			idxB := leftover[i+1]
			p2 = slots[idxB]
			slotIdxs = append(slotIdxs, idxB)
		}
		indexed = append(indexed, pdfIndexedPair{
			pair:     pdfBracketPair{P1: slots[idxA], P2: p2},
			minIdx:   idxA,
			slotIdxs: slotIdxs,
		})
	}

	// Primary key: BracketPos, which restores true bracket-tree adjacency
	// regardless of arrival order -- this is what fixes a pair actually
	// combining non-adjacent quarters/halves (see pdfMatchSlot.BracketPos).
	// Secondary key: minIdx, a fallback for slots with no (or tied)
	// BracketPos that keeps the prior top-to-bottom rendering order.
	sort.SliceStable(indexed, func(i, j int) bool {
		bi, bj := pdfPairBracketPos(indexed[i].pair), pdfPairBracketPos(indexed[j].pair)
		if bi != bj {
			return bi < bj
		}
		return indexed[i].minIdx < indexed[j].minIdx
	})

	pairs = make([]pdfBracketPair, len(indexed))
	parentIndex = make([]int, len(slots))
	for i := range parentIndex {
		parentIndex[i] = -1
	}
	for newPos, ip := range indexed {
		pairs[newPos] = ip.pair
		for _, si := range ip.slotIdxs {
			parentIndex[si] = newPos
		}
	}
	return pairs, parentIndex
}

// pdfPairBracketPos returns pr's lower BracketPos, or a large sentinel when
// neither slot has a resolved player, so ties fall back to minIdx instead of
// being reshuffled -- see domain/bracket.pairBracketPos.
func pdfPairBracketPos(pr pdfBracketPair) int {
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

// sortPdfPairsByBracketPos restores true bracket-tree adjacency order
// across pairs gathered from real match data in arbitrary (DB row) order --
// see domain/bracket.sortPairsByBracketPos.
func sortPdfPairsByBracketPos(pairs []pdfBracketPair) {
	sort.SliceStable(pairs, func(i, j int) bool {
		return pdfPairBracketPos(pairs[i]) < pdfPairBracketPos(pairs[j])
	})
}

// resolveCenterCollisions nudges a round's box-center Y coordinates apart in
// place so no two are closer than minGap. Two sibling boxes can land on the
// exact same vertical midpoint even though their feeder pairs are different
// and both correct -- e.g. feeders {5,6} and {4,7} both average to 5.5 --
// because real-match-based pairing (see groupPdfSlotsByRealMatches) doesn't
// guarantee feeder-pair averages are distinct. Left alone, the later-drawn
// box silently overwrites/hides the earlier one. Boxes are nudged in
// ascending-Y order so a round with no collision is left untouched.
func resolveCenterCollisions(centers []float64, minGap float64) {
	order := make([]int, len(centers))
	for j := range order {
		order[j] = j
	}
	sort.SliceStable(order, func(a, b int) bool {
		return centers[order[a]] < centers[order[b]]
	})
	for i := 1; i < len(order); i++ {
		prev, cur := order[i-1], order[i]
		if centers[cur] < centers[prev]+minGap {
			centers[cur] = centers[prev] + minGap
		}
	}
}

// firstRoundPdfPairsFromRealMatches reconstructs round 1's pairing directly
// from recorded matches instead of a hypothetical seeded arrangement, for a
// division whose knockout bracket has actually started/finished but whose
// seed order (from a saved "Bracket Draw"/"Knockout Seeds" group, or
// recomputed via getITTFKnockoutSeeds when there's no saved group) doesn't
// reproduce the pairing actually played -- recomputing from *current* group
// standings/GroupPassCount can silently diverge from whatever seeding was
// used at draw time. A seeded-arrangement pairing that doesn't match reality
// makes every later round's "does a real match exist between these two
// players" lookup fail, so the whole bracket beyond round 1 renders as
// unresolved/BYE even though it's fully played with a real champion. See the
// identical fix in domain/bracket.firstRoundPairsFromRealMatches.
//
// Returns nil (caller falls back to the projected/preview pairing) when
// there's no real match yet for this division at any elimination stage --
// nothing has actually been drawn/played, so a preview is exactly what
// should be shown.
func firstRoundPdfPairsFromRealMatches(t *event.Event, divID string, players []*player.Player) []pdfBracketPair {
	stages := pdfEliminationStageOrder()

	roster := make(map[string]bool, len(players))
	for _, p := range players {
		if p != nil {
			roster[p.ID] = true
		}
	}

	firstIdx := -1
	var firstStageMatches []*event.Match
	for i, stage := range stages {
		if ms := matchesAtPdfStageForRoster(t, stage, roster); len(ms) > 0 {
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
	// even though they're discovered in arbitrary DB order -- see
	// domain/bracket.firstRoundPairsFromRealMatches's identical helper.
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
	providers := make([]pdfBracketPair, 0, len(firstStageMatches))
	idxByPlayer := make(map[string]int, len(firstStageMatches)*2)
	for _, m := range firstStageMatches {
		// A stale/duplicate match row (bad DivisionID tagging, forfeit
		// correction leftovers, etc.) can feature a player who already has a
		// provider from an earlier row in this loop -- see
		// domain/bracket.firstRoundPairsFromRealMatches's identical guard.
		if _, ok := idxByPlayer[m.TeamA[0].ID]; ok {
			continue
		}
		if _, ok := idxByPlayer[m.TeamB[0].ID]; ok {
			continue
		}
		idx := len(providers)
		providers = append(providers, pdfBracketPair{
			P1: &pdfMatchSlot{Seed: seedOf[m.TeamA[0].ID], Player: m.TeamA[0], BracketPos: bracketPosFor(m.TeamA[0].ID, idx*2)},
			P2: &pdfMatchSlot{Seed: seedOf[m.TeamB[0].ID], Player: m.TeamB[0], BracketPos: bracketPosFor(m.TeamB[0].ID, idx*2+1)},
		})
		idxByPlayer[m.TeamA[0].ID] = idx
		idxByPlayer[m.TeamB[0].ID] = idx
	}
	var nextStageMatches []*event.Match
	if firstIdx+1 < len(stages) {
		nextStageMatches = matchesAtPdfStageForRoster(t, stages[firstIdx+1], roster)
		for _, m := range nextStageMatches {
			for _, side := range [2]*player.Player{m.TeamA[0], m.TeamB[0]} {
				if _, ok := idxByPlayer[side.ID]; !ok {
					idxByPlayer[side.ID] = len(providers)
					providers = append(providers, pdfBracketPair{P1: &pdfMatchSlot{Seed: seedOf[side.ID], Player: side, BracketPos: bracketPosFor(side.ID, len(providers))}})
				}
			}
		}
	}

	// A bye leaves no match behind until its holder plays round 2, so give
	// every other player who skipped round 1 a slot of their own -- otherwise
	// they vanish as soon as round 1 is created and the whole bracket shrinks.
	// Only when the matches found really are round 1 of a bracket this size.
	if stages[firstIdx] == pdfStageNameForCount(arrangementSize/2) {
		for _, p := range players {
			if len(providers) >= arrangementSize/2 {
				break
			}
			if p == nil {
				continue
			}
			if _, ok := idxByPlayer[p.ID]; !ok {
				idxByPlayer[p.ID] = len(providers)
				bye := &pdfMatchSlot{Seed: seedOf[p.ID], Player: p, BracketPos: bracketPosFor(p.ID, len(providers))}
				if bye.BracketPos%2 == 0 {
					providers = append(providers, pdfBracketPair{P1: bye})
				} else {
					providers = append(providers, pdfBracketPair{P2: bye})
				}
			}
		}
	}

	// Group providers two-at-a-time by round 2's real matches -- whichever
	// two providers actually played each other next, per the recorded
	// data, rather than by position -- since a bye's actual round-2
	// opponent isn't necessarily adjacent in providers/minSeed order.
	used := make([]bool, len(providers))
	pairs := make([]pdfBracketPair, 0, len(providers))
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
		pairs = append(pairs, pdfBracketPair{})
	}

	sortPdfPairsByBracketPos(pairs)
	return pairs
}

func buildPdfBracketRounds(t *event.Event, divID string, players []*player.Player) []pdfRoundView {
	if len(players) == 0 {
		return nil
	}
	unresolvedSlot := &pdfMatchSlot{Seed: 0, Player: nil}

	roster := make(map[string]bool, len(players))
	for _, p := range players {
		if p != nil {
			roster[p.ID] = true
		}
	}

	current := firstRoundPdfPairsFromRealMatches(t, divID, players)
	if current == nil {
		size := nextPow2(len(players))
		if size < 2 {
			size = 2
		}
		arrangement := getSeedingArrangement(size)

		for i := 0; i < len(arrangement); i += 2 {
			s1 := arrangement[i] - 1
			s2 := -1
			if i+1 < len(arrangement) {
				s2 = arrangement[i+1] - 1
			}

			var p1, p2 *pdfMatchSlot
			if s1 >= 0 && s1 < len(players) {
				p1 = &pdfMatchSlot{Seed: s1 + 1, Player: players[s1], BracketPos: i}
			}
			if s2 >= 0 && s2 < len(players) {
				p2 = &pdfMatchSlot{Seed: s2 + 1, Player: players[s2], BracketPos: i + 1}
			}
			current = append(current, pdfBracketPair{P1: p1, P2: p2})
		}
	}

	var rounds []pdfRoundView

	bestOfForStage := func(stage string) int {
		for _, r := range t.StageRules {
			if r.Stage == stage {
				return r.BestOf
			}
		}
		return 5
	}

	for len(current) > 1 {
		var rvMatches []pdfBracketMatchView

		rem := len(current)
		stageNameCurrent := pdfStageNameForCount(rem)

		getWinner := func(m pdfBracketPair) *pdfMatchSlot {
			if m.P1 == unresolvedSlot || m.P2 == unresolvedSlot {
				return unresolvedSlot
			}

			v1 := m.P1 != nil && m.P1.Player != nil
			v2 := m.P2 != nil && m.P2.Player != nil

			if !v1 && !v2 {
				return nil
			}
			if v1 && !v2 {
				return m.P1
			}
			if !v1 && v2 {
				return m.P2
			}

			for k := range t.Matches {
				tm := t.Matches[k]
				if tm.TeamMatchID != nil {
					continue
				}
				if tm.Stage != stageNameCurrent {
					continue
				}
				if tm.Status == event.StatusFinished && len(tm.TeamA) > 0 && len(tm.TeamB) > 0 {
					if tm.TeamA[0].ID == m.P1.Player.ID && tm.TeamB[0].ID == m.P2.Player.ID {
						if tm.WinnerTeam == "A" {
							return m.P1
						} else {
							return m.P2
						}
					}
					if tm.TeamA[0].ID == m.P2.Player.ID && tm.TeamB[0].ID == m.P1.Player.ID {
						if tm.WinnerTeam == "A" {
							return m.P2
						} else {
							return m.P1
						}
					}
				}
			}
			return unresolvedSlot
		}

		winners := make([]*pdfMatchSlot, len(current))
		for i, pr := range current {
			winners[i] = getWinner(pr)
		}

		for i := 0; i < len(current); i++ {
			p1 := current[i].P1
			p2 := current[i].P2
			var foundMatch *event.Match
			if p1 != nil && p2 != nil && p1.Player != nil && p2.Player != nil {
				for k := range t.Matches {
					tm := t.Matches[k]
					if tm.TeamMatchID != nil {
						continue
					}
					if tm.Stage != stageNameCurrent {
						continue
					}
					if len(tm.TeamA) > 0 && len(tm.TeamB) > 0 {
						if (tm.TeamA[0].ID == p1.Player.ID && tm.TeamB[0].ID == p2.Player.ID) || (tm.TeamA[0].ID == p2.Player.ID && tm.TeamB[0].ID == p1.Player.ID) {
							foundMatch = &t.Matches[k]
							break
						}
					}
				}
			}

			rvMatches = append(rvMatches, pdfBracketMatchView{
				Player1: p1,
				Player2: p2,
				Match:   foundMatch,
				Stage:   stageNameCurrent,
				BestOf:  bestOfForStage(stageNameCurrent),
			})
		}

		name := fmt.Sprintf("Round of %d", len(current)*2)
		if len(current) == 4 {
			name = "Quarter-Finals"
		} else if len(current) == 2 {
			name = "Semi-Finals"
		} else if len(current) == 1 {
			name = "Final"
		}

		// Group this round's winners into the next round's pairs using the
		// next stage's actual recorded matches -- see
		// groupPdfSlotsByRealMatches / firstRoundPdfPairsFromRealMatches.
		// nextIndex is captured before the round is appended so the round's
		// own connector-line geometry can follow the real pairing instead of
		// assuming winner 2*j/2*j+1 feeds pairs[j].
		nextStageName := pdfStageNameForCount(len(current) / 2)
		var nextIndex []int
		current, nextIndex = groupPdfSlotsByRealMatches(winners, matchesAtPdfStageForRoster(t, nextStageName, roster))

		rounds = append(rounds, pdfRoundView{Name: name, Matches: rvMatches, NextIndex: nextIndex})
	}

	if len(current) > 0 {
		var finalMatch *event.Match
		p1 := current[0].P1
		p2 := current[0].P2
		var champion *pdfMatchSlot

		bothFinalistsKnown := p1 != nil && p1.Player != nil && p2 != nil && p2.Player != nil

		if bothFinalistsKnown {
			for k := range t.Matches {
				tm := t.Matches[k]
				if tm.TeamMatchID != nil {
					continue
				}
				if tm.Stage != "final" {
					continue
				}
				if len(tm.TeamA) > 0 && len(tm.TeamB) > 0 {
					if (tm.TeamA[0].ID == p1.Player.ID && tm.TeamB[0].ID == p2.Player.ID) || (tm.TeamA[0].ID == p2.Player.ID && tm.TeamB[0].ID == p1.Player.ID) {
						finalMatch = &t.Matches[k]
						if tm.Status == event.StatusFinished {
							if tm.WinnerTeam == "A" {
								if tm.TeamA[0].ID == p1.Player.ID {
									champion = p1
								} else {
									champion = p2
								}
							} else {
								if tm.TeamB[0].ID == p1.Player.ID {
									champion = p1
								} else {
									champion = p2
								}
							}
						}
						break
					}
				}
			}
		}

		rounds = append(rounds, pdfRoundView{
			Name: "🏆 Final",
			Matches: []pdfBracketMatchView{
				{
					Player1: p1,
					Player2: p2,
					Match:   finalMatch,
					Stage:   "final",
					BestOf:  bestOfForStage("final"),
				},
			},
			// The Final always feeds the single Champion box (index 0) when
			// one is appended below.
			NextIndex: []int{0},
		})

		if champion != nil {
			rounds = append(rounds, pdfRoundView{
				Name: "Champion",
				Matches: []pdfBracketMatchView{
					{Player1: champion, Player2: nil},
				},
			})
		}
	}

	return rounds
}
