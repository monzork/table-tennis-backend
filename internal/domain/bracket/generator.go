package bracket

import (
	"cmp"
	"fmt"
	"math"
	"math/bits"
	"slices"
	"sort"
	"strconv"
	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"strings"

	"github.com/google/uuid"
)

type Bracket struct {
	Event     *event.Event
	Type      string
	Format    string
	Divisions []Division
	IsPublic  bool
	T         map[string]string
}

type Division struct {
	ID             string
	Name           string
	Color          string
	MinElo         int16
	MaxElo         *int16
	IsUnclassified bool
	Players        []*player.Player

	// UnassignedPlayers are division participants not present in any of this
	// division's Groups — e.g. someone enrolled after group seeding was
	// already generated/locked. Only populated for groups_elimination /
	// single_division_multiple_brackets formats, where group membership is
	// meaningful.
	UnassignedPlayers []*player.Player

	// GroupID is the DB group ID for elimination-format seeding draw.
	// Empty for rounds-robin / groups-elimination divisions.
	GroupID string

	Format             string
	Standings          []PlayerStanding
	RoundRobinMatches  []Match
	RoundRobinFinished bool

	Groups            []Group
	AllGroupsFinished bool

	KnockoutBrackets []KnockoutBracket
}

type KnockoutBracket struct {
	Tier         int
	Name         string
	Advancing    []*player.Player
	GroupID      string
	Rounds       []Round
	RoundsLeft   []Round
	RoundsRight  []Round
	RoundsCenter []Round
	// Placements maps player ID to a short placement label ("Champion",
	// "Finalist", "3rd Place", "Quarter-Finals", ...) -- see
	// PlayerPlacements. Empty for a player with no finished match yet.
	Placements map[string]string
	// Started is true once this tier's first round has at least one real,
	// persisted Match (i.e. StartKnockoutStageUseCase has actually run for
	// it) rather than only the live-computed seeding preview. Formats with
	// no separate "Start Bracket" step (elimination, double_elimination) are
	// always Started — there's nothing to gate.
	Started bool
}

// roundHasRealMatch reports whether any match slot in the round already has
// a persisted event.Match backing it (as opposed to being purely a
// projected pairing computed from seeding/standings).
func roundHasRealMatch(round Round) bool {
	for _, m := range round.Matches {
		if m.Match != nil {
			return true
		}
	}
	return false
}

type PlayerStanding = event.PlayerStanding

type Group struct {
	ID        string
	Name      string
	Players   []*player.Player
	Standings []PlayerStanding
	Matches   []Match
	Finished  bool
}

type Match struct {
	Player1 *player.Player
	Player2 *player.Player
	Match   *event.Match
	Stage   string
	BestOf  int
}

type Round struct {
	Name    string
	Matches []BracketMatch
}

type BracketMatch struct {
	Player1 *MatchSlot
	Player2 *MatchSlot
	Match   *event.Match
	Stage   string
	BestOf  int
}

type MatchSlot struct {
	Seed   int
	Player *player.Player
	// BracketPos is the slot's 0-based leaf position in the canonical
	// seeding arrangement (getSeedingArrangement) at the bracket's initial
	// size. Positions are laid out so that any two sibling slots at any
	// round always land in a contiguous half of the array -- pairing (or
	// sorting a round's pairs) by ascending BracketPos therefore recovers
	// the true bracket-tree adjacency, independent of the arbitrary order
	// real match rows come back from the DB in. See sortPairsByBracketPos.
	BracketPos int
}

// player1IsTeamA reports whether Player1 corresponds to the underlying match's
// TeamA side. Player1/Player2 are assigned by bracket seed position, which does
// not necessarily match TeamA/TeamB in the stored match record, so score and
// winner display must resolve through this rather than assuming Player1==TeamA.
func (bm BracketMatch) player1IsTeamA() bool {
	if bm.Match == nil || bm.Player1 == nil || bm.Player1.Player == nil || len(bm.Match.TeamA) == 0 {
		return true
	}
	return bm.Match.TeamA[0].ID == bm.Player1.Player.ID
}

// Player1Score and Player2Score return the correct score for each displayed
// slot, regardless of which side (TeamA/TeamB) that slot actually is.
func (bm BracketMatch) Player1Score() int {
	if bm.Match == nil {
		return 0
	}
	if bm.player1IsTeamA() {
		return bm.Match.ScoreA()
	}
	return bm.Match.ScoreB()
}

func (bm BracketMatch) Player2Score() int {
	if bm.Match == nil {
		return 0
	}
	if bm.player1IsTeamA() {
		return bm.Match.ScoreB()
	}
	return bm.Match.ScoreA()
}

// Player1Won and Player2Won report whether the displayed slot is the winner.
func (bm BracketMatch) Player1Won() bool {
	if bm.Match == nil {
		return false
	}
	if bm.player1IsTeamA() {
		return bm.Match.WinnerTeam == "A"
	}
	return bm.Match.WinnerTeam == "B"
}

func (bm BracketMatch) Player2Won() bool {
	if bm.Match == nil {
		return false
	}
	if bm.player1IsTeamA() {
		return bm.Match.WinnerTeam == "B"
	}
	return bm.Match.WinnerTeam == "A"
}

// divisionMatchesEventCategory reports whether a division's gender band applies
// to an event's category. By default (useGenderDivisions=false, which is every
// event created before that flag existed) only gender-agnostic ("both")
// divisions apply, exactly as before this flag was introduced -- gender-
// specific divisions stay completely invisible to those events. Events that
// opt in (useGenderDivisions=true) flip this: only the gender-specific
// division matching their own single-gender ("men"/"women") category applies,
// and the shared "both" bands are hidden instead, so the two schemes never mix
// within one event. A "mixed"/"open" event has no single gender for gendered
// bands to be scaled against, so it never sees gender-specific divisions.
func divisionMatchesEventCategory(d *division.Division, eventCategory string, useGenderDivisions bool) bool {
	isGenderSpecific := d.Gender != "" && !strings.EqualFold(d.Gender, "both")
	if useGenderDivisions {
		if !isGenderSpecific {
			return false
		}
		switch eventCategory {
		case "men":
			return strings.EqualFold(d.Gender, "M")
		case "women":
			return strings.EqualFold(d.Gender, "F")
		default:
			return false
		}
	}
	return !isGenderSpecific
}

func BuildBracket(t *event.Event, divs []*division.Division, tmap map[string]string) *Bracket {
	vm := &Bracket{
		Event:     t,
		Type:      t.Type,
		Format:    t.Format,
		Divisions: []Division{},
		T:         tmap,
	}

	var participants []*player.Player
	if t.Type == "teams" || t.Type == "doubles" || t.Type == "mixed_doubles" {
		participants = make([]*player.Player, len(t.Teams))
		for i, team := range t.Teams {
			avgElo := int16(1000)
			if len(team.Players) > 0 {
				sum := int32(0)
				for _, p := range team.Players {
					if t.Type == "doubles" || t.Type == "mixed_doubles" {
						sum += int32(p.DoublesElo)
					} else {
						sum += int32(p.SinglesElo)
					}
				}
				avgElo = int16(sum / int32(len(team.Players)))
			}
			participants[i] = &player.Player{
				ID:         team.ID,
				FirstName:  team.Name,
				LastName:   " (Team)",
				SinglesElo: avgElo,
				DoublesElo: avgElo,
			}
		}
	} else {
		participants = make([]*player.Player, len(t.Participants))
		copy(participants, t.Participants)
	}

	// Sort participants by correct Elo
	sort.Slice(participants, func(i, j int) bool {
		ei := participants[i].SinglesElo
		ej := participants[j].SinglesElo
		if t.Type == "doubles" || t.Type == "mixed_doubles" {
			ei = participants[i].DoublesElo
			ej = participants[j].DoublesElo
		}
		return ei > ej
	})

	// Gender-specific bands only apply to "men"/"women" events. An event using
	// them but opened to both genders matches no band at all, so play it as a
	// single bracket rather than listing everyone as unclassified.
	genderBandsUnusable := t.UseGenderDivisions && t.EventCategory != "men" && t.EventCategory != "women"

	if t.SkipElo || t.SkipDivisionSplit || genderBandsUnusable || t.Format == "single_division_multiple_brackets" {
		openPlayers := participants
		var openGroupID string
		if t.Format == "elimination" {
			if g := findGroupByPlayers(t, openPlayers); g != nil {
				openGroupID = g.ID
				if len(g.Players) > 0 {
					openPlayers = g.Players
				}
			}
		}
		// A non-empty, stable division ID is required here even though there's
		// no real division row backing it: the "Start Knockout" button posts to
		// /admin/events/:id/divisions/:divId/start-knockout using this exact ID,
		// and StartKnockoutStageUseCase matches it back against a fresh
		// BuildBracket call — an empty ID collapsed that URL to a double slash
		// and 404'd for every SkipElo/SkipDivisionSplit/single_division_multiple
		// _brackets event (e.g. every hand-picked "Open" category tournament).
		dv := buildDivisionView(t, "open", "Open Bracket", "", 0, nil, false, openPlayers)
		dv.GroupID = openGroupID
		vm.Divisions = append(vm.Divisions, dv)
		return vm
	}

	assignedMap := make(map[string]bool)

	// Valid divisions for event type
	var validDivs []*division.Division
	for _, d := range divs {
		if !t.SkipElo && d.MinElo == 0 && d.MaxElo == nil {
			// Skip "0-infinite" divisions (like 'No Division') for Elo events
			continue
		}
		if (d.Category == "both" || d.Category == t.Type) && divisionMatchesEventCategory(d, t.EventCategory, t.UseGenderDivisions) {
			validDivs = append(validDivs, d)
		}
	}

	for _, d := range validDivs {
		var dPlayers []*player.Player
		var divGroupID string
		name := d.Name
		if strings.HasSuffix(strings.ToLower(name), " division") {
			name = name[:len(name)-9]
		}

		if t.Format == "elimination" {
			// Find the bracket-draw group generated for this division. Groups are
			// named "<division name> - Bracket Draw" at generation time, so match
			// on that stable name instead of re-deriving membership from each
			// player's current Elo — a player's Elo can be edited after the group
			// was generated, which would otherwise let the same group satisfy more
			// than one division's Elo range and be shown under both.
			expectedGroupName := d.Name + " - Bracket Draw"
			for i := range t.Groups {
				if t.Groups[i].Name != expectedGroupName {
					continue
				}
				divGroupID = t.Groups[i].ID
				dPlayers = t.Groups[i].Players
				for _, p := range dPlayers {
					assignedMap[p.ID] = true
				}
				break
			}
		} else if t.Format == "groups_elimination" || t.Format == "single_division_multiple_brackets" {
			// Same stability concern as above: group-stage groups are named
			// "<division name> - Group X" at generation time. Prefer that stable
			// membership over re-deriving it from each player's current Elo,
			// which can drift away from the band a player was actually seeded
			// into (e.g. after a later Elo-normalization pass) and silently
			// split/misplace an already-played division's groups.
			prefix := d.Name + " - "
			seen := make(map[string]bool)
			for i := range t.Groups {
				if !strings.HasPrefix(t.Groups[i].Name, prefix) || strings.Contains(t.Groups[i].Name, "Knockout Seeds") {
					continue
				}
				for _, p := range t.Groups[i].Players {
					if seen[p.ID] {
						continue
					}
					seen[p.ID] = true
					dPlayers = append(dPlayers, p)
					assignedMap[p.ID] = true
				}
			}
		}

		// For groups_elimination/single_division_multiple_brackets, still fill
		// in via Elo even when the prefix-based lookup above already found some
		// players -- it only catches groups literally named after the
		// division, so anyone in a differently-named (but still this
		// division's) group relies on this Elo pass the same way it always
		// has (see buildGroupEliminationGroups' membership-overlap fallback).
		if len(dPlayers) == 0 || t.Format == "groups_elimination" || t.Format == "single_division_multiple_brackets" {
			for _, p := range participants {
				if assignedMap[p.ID] {
					continue
				}
				elo := p.DivisionElo()
				if t.Type == "doubles" || t.Type == "mixed_doubles" {
					elo = p.DoublesElo
				}
				if d.InRangeInclusive(elo) {
					dPlayers = append(dPlayers, p)
					assignedMap[p.ID] = true
				}
			}
		}

		if len(dPlayers) > 0 {
			dv := buildDivisionView(t, d.ID, name, d.Color, d.MinElo, d.MaxElo, false, dPlayers)
			dv.GroupID = divGroupID
			vm.Divisions = append(vm.Divisions, dv)
		}
	}

	var unassigned []*player.Player
	for _, p := range participants {
		if !assignedMap[p.ID] {
			unassigned = append(unassigned, p)
		}
	}

	if len(unassigned) > 0 {
		var unclassifiedGroupID string
		if t.Format == "elimination" {
			if g := findGroupByPlayers(t, unassigned); g != nil {
				unclassifiedGroupID = g.ID
			}
		}
		dv := buildDivisionView(t, "", "Unclassified", "", 0, nil, true, unassigned)
		dv.GroupID = unclassifiedGroupID
		vm.Divisions = append(vm.Divisions, dv)
	}

	return vm
}

// findGroupByPlayers returns the first event group that contains any of the given players.
// Returns nil if no match is found.
func findGroupByPlayers(t *event.Event, players []*player.Player) *event.Group {
	if len(players) == 0 {
		return nil
	}
	want := make(map[string]bool, len(players))
	for _, p := range players {
		want[p.ID] = true
	}
	for i := range t.Groups {
		for _, gp := range t.Groups[i].Players {
			if want[gp.ID] {
				return &t.Groups[i]
			}
		}
	}
	return nil
}

func getBestOfForStage(t *event.Event, stage string, _ string) int {
	return t.GetEffectiveStageRule(stage).BestOf
}

func buildDivisionView(t *event.Event, divID, name, color string, minElo int16, maxElo *int16, unclassified bool, players []*player.Player) Division {
	divFormat := t.Format
	dv := Division{
		ID:             divID,
		Name:           name,
		Color:          color,
		MinElo:         minElo,
		MaxElo:         maxElo,
		IsUnclassified: unclassified,
		Players:        players,
		Format:         divFormat,
	}

	if divFormat == "round_robin" {
		dv.Standings = buildStandings(players, t.Matches)
		dv.RoundRobinMatches = buildRRMatches(t, divID, players, "group")
		expectedMatches := len(players) * (len(players) - 1) / 2
		finishedMatches := 0
		for _, m := range t.Matches {
			if m.Stage == "group" && m.Status == "finished" {
				finishedMatches++
			}
		}
		dv.RoundRobinFinished = expectedMatches > 0 && finishedMatches >= expectedMatches
	} else if divFormat == "groups_elimination" || divFormat == "single_division_multiple_brackets" {
		dv.Groups, dv.AllGroupsFinished = buildGroupEliminationGroups(t, divID, name, players)

		inAGroup := make(map[string]bool)
		for _, g := range dv.Groups {
			for _, p := range g.Players {
				inAGroup[p.ID] = true
			}
		}
		for _, p := range players {
			if !inAGroup[p.ID] {
				dv.UnassignedPlayers = append(dv.UnassignedPlayers, p)
			}
		}

		if dv.AllGroupsFinished {
			bracketsCount := t.KnockoutBracketsCount
			if bracketsCount <= 0 {
				bracketsCount = 1
			}

			mainPassCount := t.GroupPassCount
			if mainPassCount == 0 {
				mainPassCount = 2
			}
			losersPassCount := t.LosersGroupPassCount
			if losersPassCount == 0 {
				losersPassCount = mainPassCount
			}

			if t.Status == "finished" || t.Status == "in_progress" {
				inferPassCount := func(tier int) int {
					seenPlayers := make(map[string]bool)
					prefix := ""
					if tier > 0 {
						prefix = fmt.Sprintf("tier%d_", tier)
					}
					for k := range t.Matches {
						m := &t.Matches[k]
						if m.DivisionID != divID || m.Stage == "group" || m.Stage == "loser_bracket" {
							continue
						}
						if tier == 0 && strings.HasPrefix(m.Stage, "tier") {
							continue
						}
						if tier > 0 && !strings.HasPrefix(m.Stage, prefix) {
							continue
						}
						for _, p := range m.TeamA {
							seenPlayers[p.ID] = true
						}
						for _, p := range m.TeamB {
							seenPlayers[p.ID] = true
						}
					}
					if len(seenPlayers) == 0 {
						return 0
					}
					maxInferred := 0
					for _, g := range dv.Groups {
						count := 0
						for _, s := range g.Standings {
							if s.Player != nil && seenPlayers[s.Player.ID] {
								count++
							}
						}
						if count > maxInferred {
							maxInferred = count
						}
					}
					return maxInferred
				}

				// With extra qualifiers some groups legitimately send one more
				// player than the rest, so the count can't be inferred.
				// Nor when the matches so far fit the configured draw: right after
				// the start, bye holders have no match and would look unqualified.
				if infMain := inferPassCount(0); infMain > 0 && t.BestExtraQualifiers <= 0 && t.KnockoutFillSize <= 0 &&
					!matchesFollowDraw(t, divID, KnockoutSeeds(dv.Groups, mainPassCount, 0, 0)) {
					mainPassCount = infMain
				}
				if bracketsCount > 1 {
					if infLoser := inferPassCount(1); infLoser > 0 {
						losersPassCount = infLoser
					}
				}
			}

			// Pre-collect any knockout groups created by manual draw
			var knockoutGroups []*event.Group
			for i := range t.Groups {
				if strings.Contains(t.Groups[i].Name, name+" -") && strings.Contains(t.Groups[i].Name, "Knockout Seeds") {
					knockoutGroups = append(knockoutGroups, &t.Groups[i])
				}
			}

			for tier := 0; tier < bracketsCount; tier++ {
				var tierAdvancing []*player.Player
				var tierGroupID string

				// Attempt to load from DB
				var kg *event.Group
				expectedName := fmt.Sprintf("%s - Tier %d Knockout Seeds", name, tier)
				if bracketsCount == 1 {
					expectedName = name + " - Knockout Seeds"
				}
				for _, g := range knockoutGroups {
					if g.Name == expectedName {
						kg = g
						break
					}
				}

				autoCount, extraCount := QualifierPlaces(dv.Groups, mainPassCount, t.BestExtraQualifiers, t.KnockoutFillSize)
				extraGroups := bestExtraGroups(dv.Groups, autoCount, extraCount)

				if kg != nil {
					tierAdvancing = kg.Players
					tierGroupID = kg.ID
				} else {
					// Build virtually from group standings
					tierGroups := make([]Group, len(dv.Groups))
					for gi, g := range dv.Groups {
						tierGroups[gi] = Group{
							ID:        g.ID,
							Name:      g.Name,
							Standings: []PlayerStanding{},
						}
						var startIdx, endIdx int
						if tier == 0 {
							startIdx = 0
							endIdx = autoCount
						} else {
							startIdx = autoCount + (tier-1)*losersPassCount
							endIdx = startIdx + losersPassCount
						}

						for idx := startIdx; idx < endIdx && idx < len(g.Standings); idx++ {
							// Already through to the main bracket as an extra qualifier.
							if tier > 0 && idx == autoCount && slices.Contains(extraGroups, gi) {
								continue
							}
							tierGroups[gi].Standings = append(tierGroups[gi].Standings, g.Standings[idx])
						}
					}
					if tier == 0 {
						tierAdvancing = KnockoutSeeds(dv.Groups, mainPassCount, t.BestExtraQualifiers, t.KnockoutFillSize)
					} else {
						tierAdvancing = buildITTFKnockoutSeeds(tierGroups, losersPassCount, nil)
					}
					tierGroupID = fmt.Sprintf("virtual-knockout-%s-tier%d", divID, tier)
				}

				tierName := "Main Bracket"
				if tier > 0 {
					tierName = fmt.Sprintf("Tier %d Bracket", tier+1)
				}
				if bracketsCount == 1 {
					tierName = ""
				}

				tierRounds := buildBracketRounds(t, divID, tierAdvancing, tier)
				left, right, center := splitKnockoutRounds(tierRounds)

				dv.KnockoutBrackets = append(dv.KnockoutBrackets, KnockoutBracket{
					Tier:         tier,
					Name:         tierName,
					Advancing:    tierAdvancing,
					GroupID:      tierGroupID,
					Rounds:       tierRounds,
					RoundsLeft:   left,
					RoundsRight:  right,
					RoundsCenter: center,
					Placements:   PlayerPlacements(tierRounds),
					Started:      len(tierRounds) > 0 && roundHasRealMatch(tierRounds[0]),
				})
			}
		}
	} else if t.Format == "double_elimination" {
		// No third place match: the losers bracket decides third. The winners
		// bracket champion isn't the event's, so that row is dropped too.
		noThird := *t
		noThird.HasThirdPlaceMatch = false
		winnersRounds := slices.DeleteFunc(buildBracketRounds(&noThird, divID, players, 0),
			func(r Round) bool { return r.Name == "Champion" })
		leftW, rightW, centerW := splitKnockoutRounds(winnersRounds)
		dv.KnockoutBrackets = append(dv.KnockoutBrackets, KnockoutBracket{
			Tier:         0,
			Name:         "Winners Bracket",
			Advancing:    players,
			GroupID:      dv.GroupID,
			Rounds:       winnersRounds,
			RoundsLeft:   leftW,
			RoundsRight:  rightW,
			RoundsCenter: centerW,
			Placements:   PlayerPlacements(winnersRounds),
			Started:      true, // double_elimination has no separate "Start Bracket" step
		})

		// Generate full dynamic losers bracket using winners rounds outcomes
		losersRounds := buildLosersBracketRounds(t, divID, len(players), winnersRounds)
		leftL, rightL, centerL := splitKnockoutRounds(losersRounds)
		dv.KnockoutBrackets = append(dv.KnockoutBrackets, KnockoutBracket{
			Tier:         1,
			Name:         "Losers Bracket",
			Advancing:    players,
			GroupID:      dv.GroupID + "-losers",
			Rounds:       losersRounds,
			RoundsLeft:   leftL,
			RoundsRight:  rightL,
			RoundsCenter: centerL,
			Placements:   PlayerPlacements(losersRounds),
			Started:      true, // double_elimination has no separate "Start Bracket" step
		})

		grandFinal := buildGrandFinalRounds(t, len(players), winnersRounds, losersRounds)
		dv.KnockoutBrackets = append(dv.KnockoutBrackets, KnockoutBracket{
			Tier:         2,
			Name:         "Grand Final",
			Advancing:    players,
			GroupID:      dv.GroupID + "-grand-final",
			Rounds:       grandFinal,
			RoundsCenter: grandFinal,
			Placements:   PlayerPlacements(grandFinal),
			Started:      true,
		})
	} else {
		tierRounds := buildBracketRounds(t, divID, players, 0)
		left, right, center := splitKnockoutRounds(tierRounds)
		dv.KnockoutBrackets = append(dv.KnockoutBrackets, KnockoutBracket{
			Tier:         0,
			Name:         "",
			Advancing:    players,
			GroupID:      dv.GroupID,
			Rounds:       tierRounds,
			RoundsLeft:   left,
			RoundsRight:  right,
			RoundsCenter: center,
			Placements:   PlayerPlacements(tierRounds),
			Started:      true, // plain elimination format has no separate "Start Bracket" step
		})
	}

	return dv
}

// splitKnockoutRounds divides each round's matches into the "left" and
// "right" halves of the visual bracket, converging on a center Final. A
// player's side is decided once, from the very first round's positional
// halves, then propagated forward round-by-round via each match's actual
// winner -- not by re-splitting every round's match list in half on its own.
// Independent per-round splitting assumes round R's left half always feeds
// round R+1's left half, which real-match-based pairing (needed to survive
// byes/forfeits -- see groupSlotsByRealMatches) does not guarantee: a
// player's own next match can legitimately land on the opposite side from
// their previous one, which made the rendered bracket show two unrelated
// players' paths crossing sides.
func splitKnockoutRounds(rounds []Round) (left, right, center []Round) {
	if len(rounds) == 0 {
		return nil, nil, nil
	}

	side := make(map[string]bool) // true = left

	first := rounds[0]
	if first.Name != "🏆 Final" && first.Name != "Champion" && first.Name != "🥉 3rd Place" {
		half := len(first.Matches) / 2
		for i, m := range first.Matches {
			isLeft := i < half
			if m.Player1 != nil && m.Player1.Player != nil {
				side[m.Player1.Player.ID] = isLeft
			}
			if m.Player2 != nil && m.Player2.Player != nil {
				side[m.Player2.Player.ID] = isLeft
			}
		}
	}

	// matchSide resolves a match's side from either of its players' already-
	// known side (a match's two players are always on the same side once
	// resolved); an unresolved/TBD match with neither player known yet
	// defaults to left, which only affects a still-empty box's placement.
	matchSide := func(m BracketMatch) bool {
		if m.Player1 != nil && m.Player1.Player != nil {
			if s, ok := side[m.Player1.Player.ID]; ok {
				return s
			}
		}
		if m.Player2 != nil && m.Player2.Player != nil {
			if s, ok := side[m.Player2.Player.ID]; ok {
				return s
			}
		}
		return true
	}

	for _, r := range rounds {
		if r.Name == "🏆 Final" || r.Name == "Champion" || r.Name == "🥉 3rd Place" {
			center = append(center, r)
			continue
		}

		var leftMatches, rightMatches []BracketMatch
		for _, m := range r.Matches {
			isLeft := matchSide(m)
			if isLeft {
				leftMatches = append(leftMatches, m)
			} else {
				rightMatches = append(rightMatches, m)
			}
			if w := getMatchWinner(m); w != nil && w.Player != nil {
				side[w.Player.ID] = isLeft
			}
		}

		left = append(left, Round{Name: r.Name, Matches: leftMatches})
		right = append(right, Round{Name: r.Name, Matches: rightMatches})
	}

	for i, j := 0, len(right)-1; i < j; i, j = i+1, j-1 {
		right[i], right[j] = right[j], right[i]
	}

	return left, right, center
}

func buildStandings(players []*player.Player, matches []event.Match) []PlayerStanding {
	return event.BuildStandings(players, matches)
}
func buildRRMatches(t *event.Event, divID string, players []*player.Player, stage string) []Match {
	var results []Match
	bestOf := getBestOfForStage(t, stage, divID)
	for i := 0; i < len(players); i++ {
		for j := i + 1; j < len(players); j++ {
			p1 := players[i]
			p2 := players[j]
			var found *event.Match
			for k := range t.Matches {
				m := t.Matches[k]
				if m.TeamMatchID != nil {
					continue
				}
				if m.Stage != stage {
					continue
				}
				if len(m.TeamA) > 0 && len(m.TeamB) > 0 {
					if (m.TeamA[0].ID == p1.ID && m.TeamB[0].ID == p2.ID) || (m.TeamA[0].ID == p2.ID && m.TeamB[0].ID == p1.ID) {
						found = &t.Matches[k]
						break
					}
				}
			}
			results = append(results, Match{
				Player1: p1,
				Player2: p2,
				Match:   found,
				Stage:   stage,
				BestOf:  bestOf,
			})
		}
	}
	return results
}

func buildGroupEliminationGroups(t *event.Event, divID string, divisionName string, players []*player.Player) ([]Group, bool) {
	// Try to load saved groups containing any players in this division first
	var divisionGroups []event.Group
	for _, g := range t.Groups {
		if strings.Contains(g.Name, "- Knockout Seeds") {
			continue
		}

		belongsToDiv := false
		prefix := divisionName + " - "
		if strings.HasPrefix(g.Name, prefix) {
			belongsToDiv = true
		} else if divisionName == "Open Bracket" && strings.HasPrefix(g.Name, "Group ") {
			belongsToDiv = true
		} else {
			for _, gp := range g.Players {
				for _, dp := range players {
					if gp.ID == dp.ID {
						belongsToDiv = true
						break
					}
				}
				if belongsToDiv {
					break
				}
			}
		}
		if belongsToDiv {
			divisionGroups = append(divisionGroups, g)
		}
	}

	if len(divisionGroups) > 0 {
		allFinished := true
		var views []Group
		for _, g := range divisionGroups {
			expectedMatches := len(g.Players) * (len(g.Players) - 1) / 2
			finished := 0
			for _, m := range t.Matches {
				if m.TeamMatchID != nil {
					continue
				}
				if m.Stage != "group" {
					continue
				}
				if len(m.TeamA) == 0 || len(m.TeamB) == 0 {
					continue
				}
				for _, p1 := range g.Players {
					for _, p2 := range g.Players {
						if p1.ID != p2.ID {
							if (m.TeamA[0].ID == p1.ID && m.TeamB[0].ID == p2.ID) || (m.TeamA[0].ID == p2.ID && m.TeamB[0].ID == p1.ID) {
								if m.Status == "finished" {
									finished++
								}
							}
						}
					}
				}
			}
			finished = finished / 2
			isFinished := expectedMatches > 0 && finished >= expectedMatches
			if !isFinished {
				allFinished = false
			}

			displayName := g.Name
			if idx := strings.Index(g.Name, " - "); idx != -1 {
				displayName = g.Name[idx+3:]
			}

			views = append(views, Group{
				ID:        g.ID,
				Name:      displayName,
				Players:   g.Players,
				Standings: buildStandings(g.Players, t.Matches),
				Matches:   buildRRMatches(t, divID, g.Players, "group"),
				Finished:  isFinished,
			})
		}
		return views, allFinished
	}

	// Fallback to snake seeding
	numGroups := t.GroupCount
	if numGroups <= 0 {
		groupSize := 4
		numGroups = int(math.Ceil(float64(len(players)) / float64(groupSize)))
	}
	if numGroups > len(players) {
		numGroups = len(players)
	}
	if numGroups == 0 {
		return []Group{}, true
	}

	groups := make([][]*player.Player, numGroups)
	for i, p := range players {
		row := i / numGroups
		col := i % numGroups
		groupIdx := col
		if row%2 != 0 {
			groupIdx = numGroups - 1 - col
		}
		groups[groupIdx] = append(groups[groupIdx], p)
	}

	allFinished := true
	var views []Group
	for i, gp := range groups {
		expectedMatches := len(gp) * (len(gp) - 1) / 2
		finished := 0
		for _, m := range t.Matches {
			if len(m.TeamA) == 0 || len(m.TeamB) == 0 {
				continue
			}
			for _, p1 := range gp {
				for _, p2 := range gp {
					if p1.ID != p2.ID {
						if (m.TeamA[0].ID == p1.ID && m.TeamB[0].ID == p2.ID) || (m.TeamA[0].ID == p2.ID && m.TeamB[0].ID == p1.ID) {
							if m.Status == "finished" {
								finished++
							}
						}
					}
				}
			}
		}
		finished = finished / 2

		isFinished := expectedMatches > 0 && finished >= expectedMatches
		if !isFinished {
			allFinished = false
		}

		gv := Group{
			ID:        uuid.New().String(),
			Name:      fmt.Sprintf("Group %c", 'A'+i),
			Players:   gp,
			Standings: buildStandings(gp, t.Matches),
			Matches:   buildRRMatches(t, divID, gp, "group"),
			Finished:  isFinished,
		}
		views = append(views, gv)
	}

	return views, allFinished
}

func nextPow2(n int) int {
	p := 1
	for p < n {
		p *= 2
	}
	return p
}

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

func getMatchWinner(m BracketMatch) *MatchSlot {
	if m.Match == nil || m.Match.Status != "finished" {
		return &MatchSlot{Seed: 0, Player: nil}
	}
	if m.Player1 != nil && m.Player1.Player != nil && m.Player2 != nil && m.Player2.Player != nil {
		if m.Match.WinnerTeam == "A" {
			if len(m.Match.TeamA) > 0 && m.Match.TeamA[0].ID == m.Player1.Player.ID {
				return m.Player1
			}
			return m.Player2
		} else {
			if len(m.Match.TeamB) > 0 && m.Match.TeamB[0].ID == m.Player1.Player.ID {
				return m.Player1
			}
			return m.Player2
		}
	}
	return &MatchSlot{Seed: 0, Player: nil}
}

func getMatchLoser(m BracketMatch) *MatchSlot {
	if m.Match == nil || m.Match.Status != "finished" {
		return &MatchSlot{Seed: 0, Player: nil}
	}
	if m.Player1 != nil && m.Player1.Player != nil && m.Player2 != nil && m.Player2.Player != nil {
		if m.Match.WinnerTeam == "A" {
			if len(m.Match.TeamA) > 0 && m.Match.TeamA[0].ID == m.Player1.Player.ID {
				return m.Player2
			}
			return m.Player1
		} else {
			if len(m.Match.TeamB) > 0 && m.Match.TeamB[0].ID == m.Player1.Player.ID {
				return m.Player2
			}
			return m.Player1
		}
	}
	return &MatchSlot{Seed: 0, Player: nil}
}

// PlayerPlacements computes, for every player who has a resolved result in
// this bracket (KnockoutBracket.Rounds), a short placement label: "Champion"
// for the bracket winner, "Finalist" for the other finalist, "3rd Place"/
// "4th Place" for a played 3rd-place match, or -- for every earlier round --
// the name of the round they were eliminated in (e.g. "Quarter-Finals",
// "Round of 16"), reusing Round.Name the same way the bracket UI's own round
// headers already do. A player with no finished match anywhere in the
// bracket yet (round not played, or still TBD) has no entry.
func PlayerPlacements(rounds []Round) map[string]string {
	var championID string
	for _, r := range rounds {
		if r.Name == "Champion" && len(r.Matches) > 0 {
			if s := r.Matches[0].Player1; s != nil && s.Player != nil {
				championID = s.Player.ID
			}
		}
	}

	placements := make(map[string]string)
	if championID != "" {
		placements[championID] = "Champion"
	}
	for _, r := range rounds {
		switch r.Name {
		case "Champion":
			// Handled above.
		case "🏆 Final":
			// Only label the other finalist once the final is actually
			// decided (championID known) -- otherwise both slots are just
			// an unplayed/projected matchup, not a real result.
			if championID == "" {
				continue
			}
			for _, m := range r.Matches {
				for _, slot := range [2]*MatchSlot{m.Player1, m.Player2} {
					if slot != nil && slot.Player != nil && slot.Player.ID != championID {
						placements[slot.Player.ID] = "Finalist"
					}
				}
			}
		case "🥉 3rd Place":
			for _, m := range r.Matches {
				if w := getMatchWinner(m); w.Player != nil {
					placements[w.Player.ID] = "3rd Place"
				}
				if l := getMatchLoser(m); l.Player != nil {
					placements[l.Player.ID] = "4th Place"
				}
			}
		default:
			for _, m := range r.Matches {
				if l := getMatchLoser(m); l.Player != nil {
					placements[l.Player.ID] = r.Name
				}
			}
		}
	}
	return placements
}

// buildLosersBracketRounds builds the double elimination losers bracket from
// the winners rounds. While building, a nil slot means nobody will ever fill it
// (a bye) and a slot without a player means the feeding match is still pending.
func buildLosersBracketRounds(t *event.Event, divID string, numPlayers int, wRounds []Round) []Round {
	size := nextPow2(numPlayers)
	if size < 4 || len(wRounds) == 0 {
		return nil
	}
	// By draw size, not len(wRounds): the winners list grows a Champion row.
	losersRoundsCount := 2*bits.TrailingZeros(uint(size)) - 2

	// dropped is the player a winners match sends down; byes only happen in the
	// first winners round.
	dropped := func(round, match int) *MatchSlot {
		if round >= len(wRounds) || match >= len(wRounds[round].Matches) {
			return &MatchSlot{}
		}
		m := wRounds[round].Matches[match]
		if round == 0 && (m.Player1 == nil || m.Player2 == nil) {
			return nil
		}
		return getMatchLoser(m)
	}

	var rounds []Round
	matchesInRound := size / 4

	for i := 0; i < losersRoundsCount; i++ {
		roundName := fmt.Sprintf("Losers Round %d", i+1)
		if i == losersRoundsCount-1 {
			roundName = "Losers Final"
		} else if i == losersRoundsCount-2 {
			roundName = "Losers Semifinal"
		}

		var matches []BracketMatch
		for j := 0; j < matchesInRound; j++ {
			var p1, p2 *MatchSlot
			switch {
			case i == 0:
				p1, p2 = dropped(0, 2*j), dropped(0, 2*j+1)
			case i%2 == 1:
				p1 = advancing(rounds[i-1].Matches[j])
				p2 = dropped((i+1)/2, matchesInRound-1-j)
			default:
				p1, p2 = advancing(rounds[i-1].Matches[2*j]), advancing(rounds[i-1].Matches[2*j+1])
			}

			// Attach the played match now: the next round needs its winner.
			matches = append(matches, BracketMatch{
				Player1: p1,
				Player2: p2,
				Match:   matchBetween(t, "loser_bracket", p1, p2),
				Stage:   "loser_bracket",
				BestOf:  5,
			})
		}
		rounds = append(rounds, Round{Name: roundName, Matches: matches})

		if i%2 != 0 && matchesInRound > 1 {
			matchesInRound /= 2
		}
	}

	for _, r := range rounds {
		for i := range r.Matches {
			if r.Matches[i].Player1 == nil {
				r.Matches[i].Player1 = &MatchSlot{}
			}
			if r.Matches[i].Player2 == nil {
				r.Matches[i].Player2 = &MatchSlot{}
			}
		}
	}

	return rounds
}

// advancing is the slot that goes on from a losers match, letting a player with
// no opponent through.
func advancing(m BracketMatch) *MatchSlot {
	if m.Player1 == nil {
		return m.Player2
	}
	if m.Player2 == nil {
		return m.Player1
	}
	return getMatchWinner(m)
}

// matchBetween is the recorded match of this stage between the two slots.
func matchBetween(t *event.Event, stage string, p1, p2 *MatchSlot) *event.Match {
	if p1 == nil || p2 == nil || p1.Player == nil || p2.Player == nil {
		return nil
	}
	for k := range t.Matches {
		tm := &t.Matches[k]
		if tm.TeamMatchID != nil || tm.Stage != stage || len(tm.TeamA) == 0 || len(tm.TeamB) == 0 {
			continue
		}
		a, b := tm.TeamA[0].ID, tm.TeamB[0].ID
		if (a == p1.Player.ID && b == p2.Player.ID) || (a == p2.Player.ID && b == p1.Player.ID) {
			return tm
		}
	}
	return nil
}

// buildGrandFinalRounds pairs the two bracket winners. It is a single match,
// with no second one if the winners bracket player loses it.
func buildGrandFinalRounds(t *event.Event, numPlayers int, wRounds, lRounds []Round) []Round {
	winnersFinal := bits.TrailingZeros(uint(nextPow2(numPlayers))) - 1
	if len(lRounds) == 0 || winnersFinal >= len(wRounds) {
		return nil
	}
	final := BracketMatch{
		Player1: getMatchWinner(wRounds[winnersFinal].Matches[0]),
		Player2: getMatchWinner(lRounds[len(lRounds)-1].Matches[0]),
		Stage:   "grand_final",
		BestOf:  5,
	}
	final.Match = matchBetween(t, final.Stage, final.Player1, final.Player2)

	rounds := []Round{{Name: "🏆 Final", Matches: []BracketMatch{final}}}
	if champion := getMatchWinner(final); champion.Player != nil {
		rounds = append(rounds, Round{Name: "Champion", Matches: []BracketMatch{{Player1: champion}}})
	}
	return rounds
}

type bracketPair struct {
	P1 *MatchSlot
	P2 *MatchSlot
}

// eliminationStageOrder lists knockout stage names from the earliest round
// to the final, prefixed per tier the same way buildBracketRounds computes
// stageNameCurrent below.
func eliminationStageOrder(tier int) []string {
	stages := []string{"r32", "r16", "quarterfinal", "semifinal", "final"}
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
// quarterfinal, 2 = semifinal, 1 = final, everything else = r32).
func stageNameForCount(pairCount, tier int) string {
	name := "r32"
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

func buildBracketRounds(t *event.Event, divID string, players []*player.Player, tier int) []Round {
	if len(players) == 0 {
		return nil
	}
	unresolvedSlot := &MatchSlot{Seed: 0, Player: nil}

	roster := make(map[string]bool, len(players))
	for _, p := range players {
		if p != nil {
			roster[p.ID] = true
		}
	}

	current := firstRoundPairsFromRealMatches(t, divID, tier, players)
	if current == nil {
		size := nextPow2(len(players))
		if size < 2 {
			size = 2 // Minimum bracket size
		}
		arrangement := getSeedingArrangement(size)

		for i := 0; i < len(arrangement); i += 2 {
			s1 := arrangement[i] - 1
			s2 := -1
			if i+1 < len(arrangement) {
				s2 = arrangement[i+1] - 1
			}

			var p1, p2 *MatchSlot
			if s1 >= 0 && s1 < len(players) {
				p1 = &MatchSlot{Seed: s1 + 1, Player: players[s1], BracketPos: i}
			}
			if s2 >= 0 && s2 < len(players) {
				p2 = &MatchSlot{Seed: s2 + 1, Player: players[s2], BracketPos: i + 1}
			}
			current = append(current, bracketPair{P1: p1, P2: p2})
		}
	}

	var rounds []Round

	var thirdPlaceP1, thirdPlaceP2 *MatchSlot

	for len(current) > 1 {
		var rvMatches []BracketMatch

		rem := len(current)
		stageNameCurrent := stageNameForCount(rem, tier)

		getWinner := func(m bracketPair) *MatchSlot {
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
				if tm.Status == "finished" && len(tm.TeamA) > 0 && len(tm.TeamB) > 0 {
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

		getLoser := func(m bracketPair) *MatchSlot {
			if m.P1 == unresolvedSlot || m.P2 == unresolvedSlot {
				return unresolvedSlot
			}

			v1 := m.P1 != nil && m.P1.Player != nil
			v2 := m.P2 != nil && m.P2.Player != nil

			if !v1 && !v2 {
				return nil
			}
			if v1 && !v2 {
				return nil
			}
			if !v1 && v2 {
				return nil
			}

			for k := range t.Matches {
				tm := t.Matches[k]
				if tm.TeamMatchID != nil {
					continue
				}
				if tm.Stage != stageNameCurrent {
					continue
				}
				if tm.Status == "finished" && len(tm.TeamA) > 0 && len(tm.TeamB) > 0 {
					if tm.TeamA[0].ID == m.P1.Player.ID && tm.TeamB[0].ID == m.P2.Player.ID {
						if tm.WinnerTeam == "A" {
							return m.P2
						} else {
							return m.P1
						}
					}
					if tm.TeamA[0].ID == m.P2.Player.ID && tm.TeamB[0].ID == m.P1.Player.ID {
						if tm.WinnerTeam == "A" {
							return m.P1
						} else {
							return m.P2
						}
					}
				}
			}
			return unresolvedSlot
		}

		winners := make([]*MatchSlot, len(current))
		for i, pr := range current {
			winners[i] = getWinner(pr)
		}
		if rem == 2 && t.HasThirdPlaceMatch && len(current) >= 2 {
			thirdPlaceP1 = getLoser(current[0])
			thirdPlaceP2 = getLoser(current[1])
		}

		// Save current round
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

			rvMatches = append(rvMatches, BracketMatch{
				Player1: p1,
				Player2: p2,
				Match:   foundMatch,
				Stage:   stageNameCurrent,
				BestOf:  getBestOfForStage(t, stageNameCurrent, divID),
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

		rounds = append(rounds, Round{Name: name, Matches: rvMatches})

		// Group this round's winners into the next round's pairs using the
		// next stage's actual recorded matches -- not positional adjacency,
		// which reflects a hypothetical/recomputed seeding that can diverge
		// from what was really drawn/played at every round, not just round 1
		// (see firstRoundPairsFromRealMatches/groupSlotsByRealMatches).
		nextStageName := stageNameForCount(len(current)/2, tier)
		current = groupSlotsByRealMatches(winners, matchesAtStageForRoster(t, nextStageName, roster))
	}

	// Final match block
	if len(current) > 0 {
		var finalMatch *event.Match
		p1 := current[0].P1
		p2 := current[0].P2
		var champion *MatchSlot

		// Both finalists must be known and the final match finished before crowning a champion.
		// If p2 is nil it means the other side of the bracket hasn't resolved yet — do NOT
		// advance anyone to champion in that case.
		bothFinalistsKnown := p1 != nil && p1.Player != nil && p2 != nil && p2.Player != nil

		if bothFinalistsKnown {
			for k := range t.Matches {
				tm := t.Matches[k]
				if tm.TeamMatchID != nil {
					continue
				}
				finalStage := "final"
				if tier > 0 {
					finalStage = fmt.Sprintf("tier%d_%s", tier, finalStage)
				}
				if tm.Stage != finalStage {
					continue
				}
				if len(tm.TeamA) > 0 && len(tm.TeamB) > 0 {
					if (tm.TeamA[0].ID == p1.Player.ID && tm.TeamB[0].ID == p2.Player.ID) || (tm.TeamA[0].ID == p2.Player.ID && tm.TeamB[0].ID == p1.Player.ID) {
						finalMatch = &t.Matches[k]
						// Only crown champion when the final match is actually finished
						if tm.Status == "finished" {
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
		// If only one finalist is present due to a genuine bye (size-1 bracket), allow that.
		// But do NOT auto-crown when the other side is merely unresolved.

		finalStageStr := "final"
		if tier > 0 {
			finalStageStr = fmt.Sprintf("tier%d_final", tier)
		}
		rounds = append(rounds, Round{
			Name: "🏆 Final",
			Matches: []BracketMatch{
				{
					Player1: p1,
					Player2: p2,
					Match:   finalMatch,
					Stage:   finalStageStr,
					BestOf:  getBestOfForStage(t, "final", divID),
				},
			},
		})

		// Only append the Champion row when we actually have a champion
		if champion != nil {
			rounds = append(rounds, Round{
				Name: "Champion",
				Matches: []BracketMatch{
					{Player1: champion, Player2: nil},
				},
			})
		}
	}

	if t.HasThirdPlaceMatch && (thirdPlaceP1 != nil || thirdPlaceP2 != nil) {
		var thirdPlaceMatch *event.Match
		if thirdPlaceP1 != unresolvedSlot && thirdPlaceP2 != unresolvedSlot && thirdPlaceP1 != nil && thirdPlaceP2 != nil && thirdPlaceP1.Player != nil && thirdPlaceP2.Player != nil {
			for k := range t.Matches {
				tm := t.Matches[k]
				if tm.TeamMatchID != nil {
					continue
				}
				thirdStage := "3rd_place"
				if tier > 0 {
					thirdStage = fmt.Sprintf("tier%d_%s", tier, thirdStage)
				}
				if tm.Stage != thirdStage {
					continue
				}
				if len(tm.TeamA) > 0 && len(tm.TeamB) > 0 {
					if (tm.TeamA[0].ID == thirdPlaceP1.Player.ID && tm.TeamB[0].ID == thirdPlaceP2.Player.ID) || (tm.TeamA[0].ID == thirdPlaceP2.Player.ID && tm.TeamB[0].ID == thirdPlaceP1.Player.ID) {
						thirdPlaceMatch = &t.Matches[k]
						break
					}
				}
			}
		}

		thirdStageStr := "3rd_place"
		if tier > 0 {
			thirdStageStr = fmt.Sprintf("tier%d_3rd_place", tier)
		}
		rounds = append(rounds, Round{
			Name: "🥉 3rd Place",
			Matches: []BracketMatch{
				{
					Player1: thirdPlaceP1,
					Player2: thirdPlaceP2,
					Match:   thirdPlaceMatch,
					Stage:   thirdStageStr,
					BestOf:  getBestOfForStage(t, "3rd_place", divID),
				},
			},
		})
	}

	return rounds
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
