package event

import (
	"fmt"
	"log/slog"
	"sort"
	"time"

	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/match"
	"table-tennis-backend/internal/domain/player"
)

// RatingResult is everything one event does to ratings, ready to persist.
type RatingResult struct {
	Changes     map[string]EloChange // by player, podium bonus included
	MatchDeltas []EloDeltaUpdate
	Placements  map[string]PlacementDetail
}

// RatePeriod is the domain service that rates a whole event, shared by
// finishing and recalculating it.
//
// It uses the participants and matches of t as scratch space, overwriting the
// players' ratings and re-ordering t.Matches.
func RatePeriod(t *Event, snapshots []ParticipantSnapshot, divisions []*division.Division) RatingResult {
	// FIDE-style batch rating period: see the identical comment in
	// finish_event.go -- every match is calculated against the Elo each
	// player started the event with, not an evolving in-event value.
	type eloState struct {
		StartSingles int16
		StartDoubles int16
		DeltaSingles float64
		DeltaDoubles float64
		Player       *player.Player
	}
	playerElos := make(map[string]*eloState)

	partMap := make(map[string]*player.Player)
	for _, p := range t.Participants {
		partMap[p.ID] = p
	}

	for _, snap := range snapshots {
		p, ok := partMap[snap.PlayerID]
		if !ok {
			continue
		}
		singlesElo := p.EloFor(t.AgeCategory, "singles")
		if snap.EloBeforeSingles != nil {
			singlesElo = *snap.EloBeforeSingles
		}
		doublesElo := p.EloFor(t.AgeCategory, "doubles")
		if snap.EloBeforeDoubles != nil {
			doublesElo = *snap.EloBeforeDoubles
		}

		slog.Info("Participant starting Elo loaded",
			"tournamentID", t.ID,
			"playerName", fmt.Sprintf("%s %s", p.FirstName, p.LastName),
			"singlesElo", singlesElo,
			"doublesElo", doublesElo,
		)

		playerElos[snap.PlayerID] = &eloState{
			StartSingles: singlesElo,
			StartDoubles: doublesElo,
			Player:       p,
		}
	}

	// Sort the event matches in-memory by UpdatedAt
	sort.SliceStable(t.Matches, func(i, j int) bool {
		tI := time.Time{}
		if t.Matches[i].UpdatedAt != nil {
			tI = *t.Matches[i].UpdatedAt
		}
		tJ := time.Time{}
		if t.Matches[j].UpdatedAt != nil {
			tJ = *t.Matches[j].UpdatedAt
		}
		return tI.Before(tJ)
	})

	// 2. Process matches chronologically
	var eloDeltaUpdates []EloDeltaUpdate
	for _, m := range t.Matches {
		// Only finished matches count: a stale winner left on a match that
		// was reset, or a double forfeit, must not move ratings.
		if m.Status != StatusFinished || m.WinnerTeam == "" || m.MatchType == "teams" {
			continue
		}

		// The players below are scratch copies of the participants: the rating
		// pool of the event's age category (open, or u11..u17, see EloFor) is
		// loaded into SinglesElo/DoublesElo, because the Elo calculation only
		// reads and writes those two fields. Callers persist the result back
		// into the right pool through the EloChange values, not through these.
		var resolvedA, resolvedB []*player.Player
		for _, p := range m.TeamA {
			state, ok := playerElos[p.ID]
			if !ok {
				state = &eloState{StartSingles: p.EloFor(t.AgeCategory, "singles"), StartDoubles: p.EloFor(t.AgeCategory, "doubles"), Player: p}
				playerElos[p.ID] = state
			}
			p.SinglesElo = state.StartSingles
			p.DoublesElo = state.StartDoubles
			resolvedA = append(resolvedA, p)
		}
		for _, p := range m.TeamB {
			state, ok := playerElos[p.ID]
			if !ok {
				state = &eloState{StartSingles: p.EloFor(t.AgeCategory, "singles"), StartDoubles: p.EloFor(t.AgeCategory, "doubles"), Player: p}
				playerElos[p.ID] = state
			}
			p.SinglesElo = state.StartSingles
			p.DoublesElo = state.StartDoubles
			resolvedB = append(resolvedB, p)
		}

		if len(resolvedA) > 0 && len(resolvedB) > 0 {
			var beforeA, beforeB []int16
			for _, p := range resolvedA {
				if m.MatchType == "doubles" {
					beforeA = append(beforeA, p.DoublesElo)
				} else {
					beforeA = append(beforeA, p.SinglesElo)
				}
			}
			for _, p := range resolvedB {
				if m.MatchType == "doubles" {
					beforeB = append(beforeB, p.DoublesElo)
				} else {
					beforeB = append(beforeB, p.SinglesElo)
				}
			}

			match.CalculateAndApplyElo(m.MatchType, resolvedA, resolvedB, m.WinnerTeam)

			// A forfeit is a walkover, not a played match: the side that
			// defaulted still loses Elo like any other loss, but the side
			// that won by default gains nothing. Revert the winning side
			// back to its before-match rating.
			if m.IsForfeit {
				winners, winnersBefore := resolvedA, beforeA
				if m.WinnerTeam == "B" {
					winners, winnersBefore = resolvedB, beforeB
				}
				for i, p := range winners {
					if m.MatchType == "doubles" {
						p.UpdateDoublesElo(winnersBefore[i])
					} else {
						p.UpdateSinglesElo(winnersBefore[i])
					}
				}
			}

			var afterA, afterB []int16
			for _, p := range resolvedA {
				if m.MatchType == "doubles" {
					afterA = append(afterA, p.DoublesElo)
				} else {
					afterA = append(afterA, p.SinglesElo)
				}
			}
			for _, p := range resolvedB {
				if m.MatchType == "doubles" {
					afterB = append(afterB, p.DoublesElo)
				} else {
					afterB = append(afterB, p.SinglesElo)
				}
			}

			descA := ""
			for i, p := range resolvedA {
				descA += fmt.Sprintf("%s %s (Elo: %d -> %d)", p.FirstName, p.LastName, beforeA[i], afterA[i])
				if i < len(resolvedA)-1 {
					descA += " & "
				}
			}
			descB := ""
			for i, p := range resolvedB {
				descB += fmt.Sprintf("%s %s (Elo: %d -> %d)", p.FirstName, p.LastName, beforeB[i], afterB[i])
				if i < len(resolvedB)-1 {
					descB += " & "
				}
			}

			slog.Info("Elo recalculation match processed",
				"matchID", m.ID,
				"matchType", m.MatchType,
				"stage", m.Stage,
				"winnerTeam", m.WinnerTeam,
				"teamA", descA,
				"teamB", descB,
			)

			deltaA := float64(afterA[0] - beforeA[0])
			deltaB := float64(afterB[0] - beforeB[0])
			eloDeltaUpdates = append(eloDeltaUpdates, EloDeltaUpdate{MatchID: m.ID, DeltaA: &deltaA, DeltaB: &deltaB})

			for _, p := range resolvedA {
				if m.MatchType == "doubles" {
					playerElos[p.ID].DeltaDoubles += deltaA
				} else {
					playerElos[p.ID].DeltaSingles += deltaA
				}
			}
			for _, p := range resolvedB {
				if m.MatchType == "doubles" {
					playerElos[p.ID].DeltaDoubles += deltaB
				} else {
					playerElos[p.ID].DeltaSingles += deltaB
				}
			}
		}
	}

	// Podium finishers earn a flat bonus besides their match results, see
	// PlacementResults.
	// The division is judged on the ratings players entered with, not the
	// ones they hold now (which already include this event on a recalculation).
	entered := *t
	entered.Participants = make([]*player.Player, len(t.Participants))
	for i, p := range t.Participants {
		start := *p
		if state, ok := playerElos[p.ID]; ok {
			start.SinglesElo, start.DoublesElo = state.StartSingles, state.StartDoubles
		}
		entered.Participants[i] = &start
	}
	placements := PlacementResults(&entered, divisions)
	for playerID, detail := range placements {
		state, ok := playerElos[playerID]
		if !ok {
			continue
		}
		if t.Type == "doubles" || t.Type == "mixed_doubles" {
			state.DeltaDoubles += detail.BonusElo
		} else {
			state.DeltaSingles += detail.BonusElo
		}
	}

	changes := make(map[string]EloChange, len(playerElos))
	for id, state := range playerElos {
		changes[id] = NewEloChange(state.StartSingles, state.StartDoubles, state.DeltaSingles, state.DeltaDoubles)
	}
	return RatingResult{Changes: changes, MatchDeltas: eloDeltaUpdates, Placements: placements}
}
