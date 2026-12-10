package bracket

import (
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

// Test-only exports for unexported helpers so external tests (package
// bracket_test) can unit-test their branches directly. getMatchWinner in
// particular is only ever invoked internally on losers-bracket rounds whose
// Match field is attached after the fact, so its "resolved" branches are
// otherwise unreachable through the public BuildBracket entry point.

func GetMatchWinnerForTest(m BracketMatch) *MatchSlot {
	return getMatchWinner(m)
}

func GetMatchLoserForTest(m BracketMatch) *MatchSlot {
	return getMatchLoser(m)
}

func BuildBracketRoundsForTest(t *event.Event, divID string, players []*player.Player, tier int) []Round {
	return buildBracketRounds(t, divID, players, tier)
}

// BracketPairForTest aliases the unexported bracketPair so external tests can
// read P1/P2 off GroupSlotsByRealMatchesForTest's result.
type BracketPairForTest = bracketPair

func GroupSlotsByRealMatchesForTest(slots []*MatchSlot, nextMatches []*event.Match) []BracketPairForTest {
	return groupSlotsByRealMatches(slots, nextMatches)
}

func SplitKnockoutRoundsForTest(rounds []Round) (left, right, center []Round) {
	return splitKnockoutRounds(rounds)
}

func StageNameForCountForTest(pairCount, tier int) string { return stageNameForCount(pairCount, tier) }
