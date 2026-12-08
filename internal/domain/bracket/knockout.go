package bracket

import (
	"fmt"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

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

func getMatchWinner(m BracketMatch) *MatchSlot {
	if m.Match == nil || m.Match.Status != event.StatusFinished {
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
	if m.Match == nil || m.Match.Status != event.StatusFinished {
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
				if tm.Status == event.StatusFinished && len(tm.TeamA) > 0 && len(tm.TeamB) > 0 {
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
