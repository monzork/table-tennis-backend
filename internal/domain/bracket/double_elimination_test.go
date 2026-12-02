package bracket

import (
	"fmt"
	"testing"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

// Knockout-only events record one match at a time. Playing every match offered
// must reach the end, byes included: n-1 matches single elimination, 2n-2 with a
// losers bracket and grand final.
func TestKnockoutOnlyPlaysThroughOneMatchAtATime(t *testing.T) {
	for _, format := range []string{"elimination", "double_elimination"} {
		for _, n := range []int{8, 12, 13, 16, 32} {
			ev := &event.Event{ID: "e", Type: "singles", Format: format}
			for i := range n {
				ev.Participants = append(ev.Participants, &player.Player{ID: fmt.Sprint(i), SinglesElo: int16(2000 - i)})
			}
			for played := true; played; {
				played = false
				for _, kb := range BuildBracket(ev, nil, nil).Divisions[0].KnockoutBrackets {
					for _, r := range kb.Rounds {
						for _, m := range r.Matches {
							if played || m.Match != nil || m.Player1 == nil || m.Player2 == nil || m.Player1.Player == nil || m.Player2.Player == nil {
								continue
							}
							ev.Matches = append(ev.Matches, event.Match{ID: fmt.Sprint(len(ev.Matches)), Stage: m.Stage, Status: "finished", WinnerTeam: "A",
								TeamA: []*player.Player{m.Player1.Player}, TeamB: []*player.Player{m.Player2.Player}})
							played = true
						}
					}
				}
			}
			want := n - 1
			if format == "double_elimination" {
				want = 2*n - 2
			}
			if len(ev.Matches) != want {
				t.Errorf("%s, %d players: %d matches, want %d", format, n, len(ev.Matches), want)
			}
		}
	}
}
