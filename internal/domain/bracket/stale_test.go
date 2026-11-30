package bracket

import (
	"testing"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

func TestIsStale(t *testing.T) {
	p := func(id string) *player.Player { return &player.Player{ID: id} }
	slot := func(id string) *MatchSlot { return &MatchSlot{Player: p(id)} }
	div := Division{KnockoutBrackets: []KnockoutBracket{{}, {Rounds: []Round{{Matches: []BracketMatch{{Player1: slot("t1"), Player2: slot("t2")}}}}}}}
	teams := []*event.Team{{ID: "t1", Players: []*player.Player{p("a")}}, {ID: "t2", Players: []*player.Player{p("b")}}}
	saved := func(x, y string) []event.Match {
		return []event.Match{{Stage: "final", TeamA: []*player.Player{p(x)}, TeamB: []*player.Player{p(y)}}}
	}

	if IsStale(div, saved("b", "a"), teams) {
		t.Error("members of the drawn teams, in either order, are not stale")
	}
	if !IsStale(div, saved("a", "c"), teams) {
		t.Error("a pairing that is no longer drawn is stale")
	}
}
