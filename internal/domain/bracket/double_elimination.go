package bracket

import (
	"fmt"
	"math/bits"

	"table-tennis-backend/internal/domain/event"
)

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
