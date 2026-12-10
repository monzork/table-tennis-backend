package bracket_test

import (
	"fmt"
	"testing"

	"table-tennis-backend/internal/domain/bracket"
	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

func singleElimEntrants(n int) *bracket.KnockoutBracket {
	players := make([]*player.Player, n)
	for i := range players {
		players[i] = &player.Player{ID: fmt.Sprintf("p%d", i+1), FirstName: "P", LastName: fmt.Sprint(i + 1), Gender: "M", SinglesElo: int16(1500 - 10*i)}
	}
	ev := &event.Event{ID: "t", Type: "singles", Format: "single_elimination", EventCategory: "open", KnockoutBracketsCount: 1, Participants: players}
	divs := []*division.Division{{ID: "d", Name: "Open", Category: "both", MinElo: 1}}
	br := bracket.BuildBracket(ev, divs, nil)
	if len(br.Divisions) == 0 || len(br.Divisions[0].KnockoutBrackets) == 0 {
		return nil
	}
	return &br.Divisions[0].KnockoutBrackets[0]
}

func slotID(s *bracket.MatchSlot) string {
	if s == nil || s.Player == nil {
		return ""
	}
	return s.Player.ID
}

// Brackets whose size is not a power of two are padded with byes that go to
// the top seeds; every entrant must appear exactly once in the first round.
func TestSingleElimination_OddAndTinyBracketSizes(t *testing.T) {
	for _, tc := range []struct{ n, size int }{{1, 2}, {2, 2}, {3, 4}, {5, 8}, {6, 8}, {7, 8}} {
		kb := singleElimEntrants(tc.n)
		if kb == nil || len(kb.Rounds) == 0 {
			t.Fatalf("n=%d: no bracket built", tc.n)
		}
		first := kb.Rounds[0]
		if len(first.Matches) != tc.size/2 {
			t.Errorf("n=%d: first round has %d matches, want %d", tc.n, len(first.Matches), tc.size/2)
		}
		seen := map[string]int{}
		byes := 0
		for _, m := range first.Matches {
			for _, id := range []string{slotID(m.Player1), slotID(m.Player2)} {
				if id == "" {
					byes++
					continue
				}
				seen[id]++
			}
		}
		if len(seen) != tc.n {
			t.Errorf("n=%d: %d distinct entrants in round one, want %d", tc.n, len(seen), tc.n)
		}
		for id, c := range seen {
			if c != 1 {
				t.Errorf("n=%d: %s appears %d times in round one", tc.n, id, c)
			}
		}
		if want := tc.size - tc.n; byes != want {
			t.Errorf("n=%d: %d byes, want %d", tc.n, byes, want)
		}
		// The best seeds are the ones left waiting for an opponent.
		for i := 1; i <= tc.size-tc.n; i++ {
			id := fmt.Sprintf("p%d", i)
			for _, m := range first.Matches {
				if (slotID(m.Player1) == id && slotID(m.Player2) != "") || (slotID(m.Player2) == id && slotID(m.Player1) != "") {
					t.Errorf("n=%d: seed %s should have a bye", tc.n, id)
				}
			}
		}
	}
	if kb := singleElimEntrants(0); kb != nil {
		t.Errorf("no entrants should give no bracket, got %+v", kb)
	}
}

func groupEvent(withSavedGroup bool, thirdMatch event.Match) (*event.Event, []*division.Division) {
	ps := []*player.Player{
		{ID: "p1", FirstName: "P", LastName: "1", SinglesElo: 1200, Gender: "M"},
		{ID: "p2", FirstName: "P", LastName: "2", SinglesElo: 1100, Gender: "M"},
		{ID: "p3", FirstName: "P", LastName: "3", SinglesElo: 1000, Gender: "M"},
	}
	ev := &event.Event{ID: "t", Type: "singles", Format: "groups_elimination", EventCategory: "open", KnockoutBracketsCount: 1, GroupPassCount: 2, Participants: ps}
	if withSavedGroup {
		ev.Groups = []event.Group{{ID: "g", EventID: "t", Name: "Open - Group A", Players: ps}}
	}
	thirdMatch.TeamA, thirdMatch.TeamB = []*player.Player{ps[1]}, []*player.Player{ps[2]}
	ev.Matches = []event.Match{
		createFinishedMatch("m1", ps[0], ps[1], "A"),
		createFinishedMatch("m2", ps[0], ps[2], "A"),
		thirdMatch,
	}
	return ev, []*division.Division{{ID: "d", Name: "Open", Category: "both", MinElo: 1}}
}

// A double forfeit will never be played, so it must not hold the group (and
// the knockout stage behind it) open forever.
func TestGroups_DoubleForfeitCountsAsComplete(t *testing.T) {
	for _, saved := range []bool{true, false} {
		ev, divs := groupEvent(saved, event.Match{ID: "m3", Stage: "group", Status: event.StatusDoubleForfeit})
		br := bracket.BuildBracket(ev, divs, nil)
		if !br.Divisions[0].AllGroupsFinished {
			t.Errorf("saved groups=%v: a group with a double forfeit should be finished", saved)
		}
		ev, divs = groupEvent(saved, event.Match{ID: "m3", Stage: "group", Status: event.StatusScheduled})
		if br = bracket.BuildBracket(ev, divs, nil); br.Divisions[0].AllGroupsFinished {
			t.Errorf("saved groups=%v: an unplayed match must keep the group open", saved)
		}
	}
}

// Without saved groups the group is derived from the roster; a finished
// knockout match between two of its players is not a group match.
func TestGroups_FallbackIgnoresNonGroupMatches(t *testing.T) {
	ev, divs := groupEvent(false, event.Match{ID: "m3", Stage: "final", Status: event.StatusFinished, WinnerTeam: "A"})
	if br := bracket.BuildBracket(ev, divs, nil); br.Divisions[0].AllGroupsFinished {
		t.Error("a finished final must not complete the group")
	}
	team := "tie"
	ev, divs = groupEvent(false, event.Match{ID: "m3", Stage: "group", Status: event.StatusFinished, WinnerTeam: "A", TeamMatchID: &team})
	if br := bracket.BuildBracket(ev, divs, nil); br.Divisions[0].AllGroupsFinished {
		t.Error("a team-tie rubber must not complete the group")
	}
}

// A walkover (forfeit) is a finished match like any other for the bracket: the
// winner moves on.
func TestSingleElimination_WalkoverAdvancesWinner(t *testing.T) {
	players := make([]*player.Player, 4)
	for i := range players {
		players[i] = &player.Player{ID: fmt.Sprintf("p%d", i+1), FirstName: "P", LastName: fmt.Sprint(i + 1), Gender: "M", SinglesElo: int16(1500 - 10*i)}
	}
	ev := &event.Event{ID: "t", Type: "singles", Format: "single_elimination", EventCategory: "open", KnockoutBracketsCount: 1, Participants: players,
		Matches: []event.Match{
			{ID: "sf0", Stage: "semifinal", Status: event.StatusFinished, IsForfeit: true, WinnerTeam: "B", TeamA: []*player.Player{players[0]}, TeamB: []*player.Player{players[3]}},
			{ID: "sf1", Stage: "semifinal", Status: event.StatusFinished, WinnerTeam: "A", TeamA: []*player.Player{players[2]}, TeamB: []*player.Player{players[1]}},
		}}
	divs := []*division.Division{{ID: "d", Name: "Open", Category: "both", MinElo: 1}}
	br := bracket.BuildBracket(ev, divs, nil)
	var final *bracket.BracketMatch
	for _, r := range br.Divisions[0].KnockoutBrackets[0].Rounds {
		if r.Name == "🏆 Final" {
			final = &r.Matches[0]
		}
	}
	if final == nil {
		t.Fatal("no final round")
	}
	got := map[string]bool{slotID(final.Player1): true, slotID(final.Player2): true}
	if !got["p4"] || !got["p3"] {
		t.Errorf("walkover winner p4 and p3 should meet in the final, got %v", got)
	}
}
