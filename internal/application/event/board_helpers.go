package event

import (
	"sort"
	"strings"
	"time"

	"table-tennis-backend/internal/domain/bracket"
	divisionDomain "table-tennis-backend/internal/domain/division"
	tournamentDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
)

// restBetweenMatches is how long a player is kept off the table after a match.
const restBetweenMatches = 15 * time.Minute

// BuildBoardCards builds scheduled, in-progress, and finished BoardCard slices from a
// single tournament event and its division definitions. The greedy rest-interleaving
// scheduler ensures players have adequate rest between matches.
func BuildBoardCards(t *tournamentDomain.Event, divs []*divisionDomain.Division) (scheduled, inProgress, finished []BoardCard) {
	return BuildBoardCardsWith(t, divs, nil)
}

// BuildBoardCardsWith is BuildBoardCards for a caller that already built the
// event's bracket; nil builds it when it is needed.
func BuildBoardCardsWith(t *tournamentDomain.Event, divs []*divisionDomain.Division, vm *bracket.Bracket) (scheduled, inProgress, finished []BoardCard) {
	nameOf := teamLabel
	idOf := func(players []*playerDomain.Player) string {
		if len(players) == 0 {
			return ""
		}
		return players[0].ID
	}

	findGroupName := func(playerID string) string {
		for _, g := range t.Groups {
			for _, p := range g.Players {
				if p.ID == playerID {
					return shortGroupName(g.Name)
				}
			}
		}
		return ""
	}

	findDivisionName := func(playerID string) string {
		if playerID == "" {
			return ""
		}
		var targetPlayer *playerDomain.Player
		for _, p := range t.Participants {
			if p.ID == playerID {
				targetPlayer = p
				break
			}
		}
		if targetPlayer == nil {
			return ""
		}
		elo := targetPlayer.DivisionElo()
		if t.Type == "doubles" || t.Type == "mixed_doubles" {
			elo = targetPlayer.DoublesElo
		}
		if d := divisionDomain.FirstForEvent(divs, t.Type, elo); d != nil {
			return d.Name
		}
		return "Open Bracket"
	}

	// 1. Process actual matches in database
	for i := range t.Matches {
		m := &t.Matches[i]
		if m.TeamMatchID != nil { // skip sub-matches
			continue
		}
		projWinA, projLossA := tournamentDomain.ProjectedEloDelta(m.MatchType, m.TeamA, m.TeamB)
		projWinB, projLossB := tournamentDomain.ProjectedEloDelta(m.MatchType, m.TeamB, m.TeamA)
		if t.SkipElo { // no Elo is applied, so don't show projections or previews
			projWinA, projLossA, projWinB, projLossB = nil, nil, nil, nil
		}

		// While the owning event hasn't been finished/recalculated yet (no
		// real EloDeltaA/B), preview a finished match's actual result from
		// current Elo instead of leaving it blank. Once the event itself is
		// finished, a still-missing delta means this match predates
		// per-match Elo tracking -- current Elo has since moved through
		// other matches, so previewing from it would show a plausible but
		// wrong number; leave it blank instead.
		eloDeltaA, eloDeltaB := m.EloDeltaA, m.EloDeltaB
		eloDeltaIsPreview := false
		if !t.SkipElo && eloDeltaA == nil && t.Status != tournamentDomain.StatusFinished && m.Status == tournamentDomain.StatusFinished && m.WinnerTeam != "" && !m.IsForfeit {
			if m.WinnerTeam == "A" {
				eloDeltaA, eloDeltaB = projWinA, projLossB
			} else {
				eloDeltaA, eloDeltaB = projLossA, projWinB
			}
			eloDeltaIsPreview = eloDeltaA != nil
		}

		card := BoardCard{
			MatchID:           m.ID,
			UpdatedAt:         m.UpdatedAt,
			Status:            m.Status,
			Stage:             m.Stage,
			BestOf:            t.GetEffectiveStageRule(m.Stage).BestOf,
			PlayerAName:       nameOf(m.TeamA),
			PlayerBName:       nameOf(m.TeamB),
			P1Id:              idOf(m.TeamA),
			P2Id:              idOf(m.TeamB),
			TableNumber:       m.TableNumber,
			ScoreA:            m.ScoreA(),
			ScoreB:            m.ScoreB(),
			LiveSet:           m.LiveSet(),
			Pin:               m.Pin,
			RoundNumber:       m.RoundNumber,
			Category:          t.EventCategory,
			ProjectedEloWinA:  projWinA,
			ProjectedEloLossA: projLossA,
			ProjectedEloWinB:  projWinB,
			ProjectedEloLossB: projLossB,
			HasProposal:       m.ProposedByPlayerID != nil,
			EloDeltaA:         eloDeltaA,
			EloDeltaB:         eloDeltaB,
			EloDeltaIsPreview: eloDeltaIsPreview,
			GroupName: func() string {
				if len(m.TeamA) > 0 {
					return findGroupName(m.TeamA[0].ID)
				}
				return ""
			}(),
			DivisionName: func() string {
				if len(m.TeamA) > 0 {
					return findDivisionName(m.TeamA[0].ID)
				}
				return ""
			}(),
		}
		if m.MatchType == "teams" {
			card.SubMatches = subMatchCards(t.Matches, m.ID, nameOf)
		}
		switch m.Status {
		case tournamentDomain.StatusInProgress:
			inProgress = append(inProgress, card)
		case tournamentDomain.StatusFinished, tournamentDomain.StatusDoubleForfeit:
			finished = append(finished, card)
		default:
			scheduled = append(scheduled, card)
		}
	}

	// 2. Identify virtual matches that should be scheduled based on the format.
	// Skipped once the division is finished: BuildBracket projects knockout pairings
	// from static seeding, not actual recorded winners, so after any upset its
	// predicted later-round pairings no longer match what was really played —
	// matchExists() then can't find them and they'd show up as phantom "scheduled"
	// matches even though the division already has a champion.
	if t.Status != tournamentDomain.StatusFinished {
		if vm == nil {
			vm = bracket.BuildBracket(t, divs, nil)
		}
		for _, dv := range vm.Divisions {
			if vm.Format == "round_robin" {
				for _, mv := range dv.RoundRobinMatches {
					if mv.Player1 != nil && mv.Player2 != nil {
						if !matchExists(t.Matches, mv.Player1.ID, mv.Player2.ID, mv.Stage) {
							groupName := findGroupName(mv.Player1.ID)
							scheduled = append(scheduled, BoardCard{
								MatchID:      "",
								Status:       tournamentDomain.StatusScheduled,
								Stage:        mv.Stage,
								BestOf:       mv.BestOf,
								PlayerAName:  playerLabel(mv.Player1),
								PlayerBName:  playerLabel(mv.Player2),
								P1Id:         mv.Player1.ID,
								P2Id:         mv.Player2.ID,
								GroupName:    groupName,
								DivisionName: dv.Name,
								Category:     t.EventCategory,
							})
						}
					}
				}
			} else if vm.Format == "groups_elimination" {
				for _, g := range dv.Groups {
					for _, mv := range g.Matches {
						if mv.Player1 != nil && mv.Player2 != nil {
							if !matchExists(t.Matches, mv.Player1.ID, mv.Player2.ID, mv.Stage) {
								scheduled = append(scheduled, BoardCard{
									MatchID:      "",
									Status:       tournamentDomain.StatusScheduled,
									Stage:        mv.Stage,
									BestOf:       mv.BestOf,
									PlayerAName:  playerLabel(mv.Player1),
									PlayerBName:  playerLabel(mv.Player2),
									P1Id:         mv.Player1.ID,
									P2Id:         mv.Player2.ID,
									GroupName:    shortGroupName(g.Name),
									DivisionName: dv.Name,
									Category:     t.EventCategory,
								})
							}
						}
					}
				}
				if dv.AllGroupsFinished {
					for _, bracket := range dv.KnockoutBrackets {
						if !bracket.Started {
							// Don't show this tier's projected pairings on the board at
							// all until an admin has actually clicked "Start Bracket" —
							// before that it's only a live-recomputed preview that can
							// still change (and, prior to the same-group-separation fix,
							// could even show an invalid pairing).
							continue
						}
						for _, round := range bracket.Rounds {
							for _, bmv := range round.Matches {
								if bmv.Player1 != nil && bmv.Player2 != nil && bmv.Player1.Player != nil && bmv.Player2.Player != nil {
									if !matchExists(t.Matches, bmv.Player1.Player.ID, bmv.Player2.Player.ID, bmv.Stage) {
										scheduled = append(scheduled, BoardCard{
											MatchID:      "",
											Status:       tournamentDomain.StatusScheduled,
											Stage:        bmv.Stage,
											BestOf:       bmv.BestOf,
											PlayerAName:  playerLabel(bmv.Player1.Player),
											PlayerBName:  playerLabel(bmv.Player2.Player),
											P1Id:         bmv.Player1.Player.ID,
											P2Id:         bmv.Player2.Player.ID,
											DivisionName: dv.Name,
											Category:     t.EventCategory,
										})
									}
								}
							}
						}
					}
				}
			} else if vm.Format == "elimination" {
				for _, bracket := range dv.KnockoutBrackets {
					for _, round := range bracket.Rounds {
						for _, bmv := range round.Matches {
							if bmv.Player1 != nil && bmv.Player2 != nil && bmv.Player1.Player != nil && bmv.Player2.Player != nil {
								if !matchExists(t.Matches, bmv.Player1.Player.ID, bmv.Player2.Player.ID, bmv.Stage) {
									scheduled = append(scheduled, BoardCard{
										MatchID:      "",
										Status:       tournamentDomain.StatusScheduled,
										Stage:        bmv.Stage,
										BestOf:       bmv.BestOf,
										PlayerAName:  playerLabel(bmv.Player1.Player),
										PlayerBName:  playerLabel(bmv.Player2.Player),
										P1Id:         bmv.Player1.Player.ID,
										P2Id:         bmv.Player2.Player.ID,
										DivisionName: dv.Name,
										Category:     t.EventCategory,
									})
								}
							}
						}
					}
				}
			}
		}
	}

	// 3. Greedy rest-interleaving scheduler
	lastActivity := make(map[string]time.Time)
	matchesPlayed := make(map[string]int)

	now := time.Now()

	// lastActivity holds the moment each player is next free to play: when
	// their last match ended plus the rest period. An in-progress match ends
	// "now" at the earliest (its UpdatedAt is the start time, not the end).
	// Walkovers aren't played, so they neither tire a player nor count as a
	// game played.
	for _, m := range t.Matches {
		if (m.Status != tournamentDomain.StatusInProgress && m.Status != tournamentDomain.StatusFinished) || m.IsForfeit {
			continue
		}
		free := now.Add(restBetweenMatches)
		if m.Status == tournamentDomain.StatusFinished && m.UpdatedAt != nil {
			free = m.UpdatedAt.Add(restBetweenMatches)
		}
		for _, p := range append(append([]*playerDomain.Player{}, m.TeamA...), m.TeamB...) {
			if lastActivity[p.ID].Before(free) {
				lastActivity[p.ID] = free
			}
			matchesPlayed[p.ID]++
		}
	}

	var reordered []BoardCard
	var unstarted []BoardCard
	var virtualScheduled []BoardCard

	for _, c := range scheduled {
		if c.MatchID == "" {
			virtualScheduled = append(virtualScheduled, c)
		} else {
			unstarted = append(unstarted, c)
		}
	}

	scheduleMatchGreedy := func(pool *[]BoardCard) {
		for len(*pool) > 0 {
			bestIdx := -1
			var bestPenalty time.Time
			var bestSum int64
			var bestMatchesPlayed int

			for i, c := range *pool {
				t1 := lastActivity[c.P1Id]
				t2 := lastActivity[c.P2Id]

				mp1 := matchesPlayed[c.P1Id]
				mp2 := matchesPlayed[c.P2Id]
				maxMp := mp1
				if mp2 > maxMp {
					maxMp = mp2
				}

				penalty := t1
				if t2.After(t1) {
					penalty = t2
				}
				sum := t1.UnixNano() + t2.UnixNano()

				// Primary sort: lowest max matches played (so everyone plays at least one game before others play their second)
				// Secondary sort: lowest penalty time (longest rested)
				// Tertiary sort: lowest sum of activity times

				if bestIdx == -1 || maxMp < bestMatchesPlayed {
					bestIdx = i
					bestMatchesPlayed = maxMp
					bestPenalty = penalty
					bestSum = sum
				} else if maxMp == bestMatchesPlayed {
					if penalty.Before(bestPenalty) {
						bestIdx = i
						bestPenalty = penalty
						bestSum = sum
					} else if penalty.Equal(bestPenalty) {
						if sum < bestSum {
							bestIdx = i
							bestPenalty = penalty
							bestSum = sum
						} else if sum == bestSum {
							if (*pool)[i].MatchID < (*pool)[bestIdx].MatchID {
								bestIdx = i
								bestPenalty = penalty
								bestSum = sum
							}
						}
					}
				}
			}

			picked := (*pool)[bestIdx]

			// Calculate estimated start time
			estStart := now
			if bestPenalty.After(now) {
				estStart = bestPenalty
			}

			// Give them the rest period before the next match they might play
			nextAvail := estStart.Add(restBetweenMatches)

			estStartCopy := estStart // Copy for pointer
			picked.EstimatedStartTime = &estStartCopy

			reordered = append(reordered, picked)

			if picked.P1Id != "" {
				lastActivity[picked.P1Id] = nextAvail
				matchesPlayed[picked.P1Id]++
			}
			if picked.P2Id != "" {
				lastActivity[picked.P2Id] = nextAvail
				matchesPlayed[picked.P2Id]++
			}
			*pool = append((*pool)[:bestIdx], (*pool)[bestIdx+1:]...)
		}
	}

	scheduleMatchGreedy(&unstarted)
	scheduleMatchGreedy(&virtualScheduled)
	scheduled = reordered

	inMatchPlayers := make(map[string]bool)
	for _, c := range inProgress {
		if c.P1Id != "" {
			inMatchPlayers[c.P1Id] = true
		}
		if c.P2Id != "" {
			inMatchPlayers[c.P2Id] = true
		}
	}
	for i := range scheduled {
		if scheduled[i].P1Id != "" && inMatchPlayers[scheduled[i].P1Id] {
			scheduled[i].P1InMatch = true
		}
		if scheduled[i].P2Id != "" && inMatchPlayers[scheduled[i].P2Id] {
			scheduled[i].P2InMatch = true
		}
		scheduled[i].QueuePosition = i + 1
	}

	// Team cards whose rubbers aren't created yet (created when the match is
	// started) still show M1..M5 as placeholders.
	if t.Type == "teams" {
		for _, cards := range [][]BoardCard{scheduled, inProgress} {
			for i := range cards {
				if len(cards[i].SubMatches) == 0 {
					cards[i].SubMatches = placeholderSubMatches(t.TeamFormat)
				}
			}
		}
	}

	SortByTable(inProgress)
	markWaiting(t.Matches, scheduled)
	return
}

// placeholderSubMatches returns the five unplayed rubbers of a team match,
// flagging the doubles rubber of the event's team format.
func placeholderSubMatches(teamFormat string) []SubMatchCard {
	doubles := 1 // olympic (default): doubles first
	if teamFormat == "corbillon" {
		doubles = 3
	} else if teamFormat == "swaythling" {
		doubles = 0 // five singles
	}
	subs := make([]SubMatchCard, teamRubbers)
	for i := range subs {
		subs[i] = SubMatchCard{Number: i + 1, IsDoubles: i+1 == doubles, Status: tournamentDomain.StatusScheduled, PlayerAName: "TBD", PlayerBName: "TBD"}
	}
	return subs
}

const teamRubbers = 5

// BuildTableVMs builds a list of TableVM values from the event's total tables,
// marking any table currently occupied by an in-progress match.
func BuildTableVMs(t *tournamentDomain.Event, excludeMatchID string, globalOccupied []int) []TableVM {
	var tables []TableVM
	if t == nil || t.NumTables <= 0 {
		return tables
	}
	used := make(map[int]bool)
	for _, m := range t.Matches {
		if m.Status == tournamentDomain.StatusInProgress && m.TableNumber != nil {
			if m.ID != excludeMatchID {
				used[*m.TableNumber] = true
			}
		}
	}
	for _, occ := range globalOccupied {
		used[occ] = true
	}
	for i := 1; i <= t.NumTables; i++ {
		tables = append(tables, TableVM{
			Number: i,
			IsUsed: used[i],
		})
	}
	return tables
}

// TableVM is a view model for a single table's availability.
type TableVM struct {
	Number int
	IsUsed bool
	// Match is the in-progress match on the table, nil when it is free or
	// taken by a match of another event.
	Match *BoardCard
}

// WithMatches sets each table's Match from the matches in progress.
func WithMatches(tables []TableVM, inProgress []BoardCard) []TableVM {
	for i := range tables {
		for j := range inProgress {
			if n := inProgress[j].TableNumber; n != nil && *n == tables[i].Number {
				tables[i].Match = &inProgress[j]
				break
			}
		}
	}
	return tables
}

// subMatchCards returns the rubbers of a team match ordered by round, numbered from 1.
func subMatchCards(matches []tournamentDomain.Match, parentID string, nameOf func([]*playerDomain.Player) string) []SubMatchCard {
	var subs []tournamentDomain.Match
	for _, m := range matches {
		if m.TeamMatchID != nil && *m.TeamMatchID == parentID {
			subs = append(subs, m)
		}
	}
	sort.SliceStable(subs, func(i, j int) bool { return subs[i].RoundNumber < subs[j].RoundNumber })
	cards := make([]SubMatchCard, len(subs))
	for i, s := range subs {
		cards[i] = SubMatchCard{Number: i + 1, IsDoubles: s.MatchType == "doubles", Status: s.Status, PlayerAName: nameOf(s.TeamA), PlayerBName: nameOf(s.TeamB), ScoreA: s.ScoreA(), ScoreB: s.ScoreB()}
	}
	return cards
}

// matchExists reports whether a match between two players already exists in the given stage.
func matchExists(matches []tournamentDomain.Match, p1ID, p2ID string, stage string) bool {
	for _, m := range matches {
		if m.TeamMatchID != nil {
			continue
		}
		if m.Stage != stage {
			continue
		}
		if len(m.TeamA) > 0 && len(m.TeamB) > 0 {
			if (m.TeamA[0].ID == p1ID && m.TeamB[0].ID == p2ID) || (m.TeamA[0].ID == p2ID && m.TeamB[0].ID == p1ID) {
				return true
			}
		}
	}
	return false
}

// BuildEventTables builds table view models for a tournament (multi-event) board.
func BuildEventTables(numTables int, inProgress []BoardCard) []TableVM {
	if numTables <= 0 {
		return nil
	}
	used := make(map[int]bool)
	for _, c := range inProgress {
		if c.TableNumber != nil {
			used[*c.TableNumber] = true
		}
	}
	tables := make([]TableVM, numTables)
	for i := 1; i <= numTables; i++ {
		tables[i-1] = TableVM{Number: i, IsUsed: used[i]}
	}
	return WithMatches(tables, inProgress)
}

// SortBoardCards sorts a slice of BoardCards alphabetically by PlayerAName for stable ordering.
func SortBoardCards(cards []BoardCard) {
	sort.Slice(cards, func(i, j int) bool {
		return cards[i].PlayerAName < cards[j].PlayerAName
	})
}

// playerLabel is how a board names a player: the full name, second names included.
func playerLabel(p *playerDomain.Player) string {
	return p.FirstNameWithSecond() + " " + p.LastNameWithSecond()
}

// teamLabel names a side of a match: the player, or both partners of a pair, in full.
func teamLabel(players []*playerDomain.Player) string {
	if len(players) == 0 {
		return "TBD"
	}
	names := make([]string, len(players))
	for i, p := range players {
		names[i] = playerLabel(p)
	}
	return strings.Join(names, " / ")
}

// shortGroupName drops the "<division> - " prefix a group is stored with.
func shortGroupName(name string) string {
	if _, short, ok := strings.Cut(name, " - "); ok {
		return short
	}
	return name
}

// markWaiting sets WaitingSince on the scheduled cards from when each free
// player last finished a match in this event.
func markWaiting(matches []tournamentDomain.Match, scheduled []BoardCard) {
	lastPlayed := map[string]time.Time{}
	for _, m := range matches {
		if m.TeamMatchID != nil || m.Status != tournamentDomain.StatusFinished || m.UpdatedAt == nil {
			continue
		}
		for _, side := range [][]*playerDomain.Player{m.TeamA, m.TeamB} {
			for _, p := range side {
				if m.UpdatedAt.After(lastPlayed[p.ID]) {
					lastPlayed[p.ID] = *m.UpdatedAt
				}
			}
		}
	}
	for i := range scheduled {
		c := &scheduled[i]
		for _, w := range []struct {
			id      string
			playing bool
		}{{c.P1Id, c.P1InMatch}, {c.P2Id, c.P2InMatch}} {
			at, ok := lastPlayed[w.id]
			if !ok || w.playing {
				continue
			}
			if c.WaitingSince == nil || at.Before(*c.WaitingSince) {
				at := at
				c.WaitingSince = &at
			}
		}
	}
}

// MarkNextUp flags the first card in the queue whose players are both free and
// past their rest.
func MarkNextUp(scheduled []BoardCard, now time.Time) {
	for i := range scheduled {
		c := &scheduled[i]
		if c.P1Id != "" && c.P2Id != "" && !c.P1InMatch && !c.P2InMatch && (c.EstimatedStartTime == nil || !c.EstimatedStartTime.After(now)) {
			c.NextUp = true
			return
		}
	}
}

// FirstFreeTable is the lowest free table number, 0 when every table is taken.
func FirstFreeTable(tables []TableVM) int {
	for _, t := range tables {
		if !t.IsUsed {
			return t.Number
		}
	}
	return 0
}
