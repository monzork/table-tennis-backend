package bracket

import (
	"testing"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

func TestUnplayedMatch(t *testing.T) {
	slot := &MatchSlot{Player: &player.Player{ID: "p"}}
	pair := func(status string) BracketMatch {
		m := BracketMatch{Player1: slot, Player2: slot}
		if status != "" {
			m.Match = &event.Match{Status: event.Status(status)}
		}
		return m
	}
	of := func(tier int, started bool, round string, m BracketMatch) *Bracket {
		return &Bracket{Divisions: []Division{{KnockoutBrackets: []KnockoutBracket{
			{Tier: tier, Started: started, Rounds: []Round{{Name: round, Matches: []BracketMatch{m}}}},
		}}}}
	}
	for name, tc := range map[string]struct {
		b    *Bracket
		want bool
	}{
		"final not played":         {of(0, false, "🏆 Final", pair("")), true},
		"final in progress":        {of(0, true, "🏆 Final", pair("in_progress")), true},
		"final played":             {of(0, true, "🏆 Final", pair("finished")), false},
		"both forfeited":           {of(0, true, "🏆 Final", pair("double_forfeit")), false},
		"bye":                      {of(0, true, "Semi-Finals", BracketMatch{Player1: slot}), false},
		"third place skipped":      {of(0, true, "🥉 3rd Place", pair("")), false},
		"consolation not started":  {of(1, false, "🏆 Final", pair("")), false},
		"consolation under way":    {of(1, true, "🏆 Final", pair("")), true},
		"round robin, no knockout": {&Bracket{Divisions: []Division{{}}}, false},
	} {
		if got := UnplayedMatch(tc.b) != nil; got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
