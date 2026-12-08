package bracket

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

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
			if m.Stage == "group" && m.Status == event.StatusFinished {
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

			if t.Status == event.StatusFinished || t.Status == event.StatusInProgress {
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
