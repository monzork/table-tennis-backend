package event_test

import (
	"testing"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

func TestCheckTeamEntry(t *testing.T) {
	man, woman := &player.Player{Gender: "M"}, &player.Player{Gender: "F"}
	team := func(members ...*player.Player) *event.Team { return &event.Team{Players: members} }
	for _, tc := range []struct {
		kind   string
		team   *event.Team
		gender string
		ok     bool
	}{
		{"doubles", nil, "M", true},
		{"doubles", team(man), "M", true},
		{"doubles", team(man, man), "M", false},
		{"mixed_doubles", team(man), "F", true},
		{"mixed_doubles", team(man), "M", false},
		{"mixed_doubles", team(man, woman), "F", false},
		{"teams", team(man, man, man), "M", true},
	} {
		if err := event.CheckTeamEntry(tc.kind, "open", tc.team, tc.gender); (err == nil) != tc.ok {
			t.Errorf("%s %+v + %s: %v", tc.kind, tc.team, tc.gender, err)
		}
	}
}

// A doubles event the admin marked mixed takes one man and one woman; an open
// one takes any pair.
func TestCheckTeamEntryByCategory(t *testing.T) {
	pair := &event.Team{Players: []*player.Player{{Gender: "M"}}}
	if event.CheckTeamEntry("doubles", "mixed", pair, "M") == nil {
		t.Error("two men accepted in mixed doubles")
	}
	if err := event.CheckTeamEntry("doubles", "mixed", pair, "F"); err != nil {
		t.Error(err)
	}
	if err := event.CheckTeamEntry("doubles", "open", pair, "M"); err != nil {
		t.Error(err)
	}
}

func TestGroupStageFinished(t *testing.T) {
	tie := "tie"
	done := event.Match{Stage: "group", Status: "finished"}
	pending := event.Match{Stage: "group", Status: "scheduled"}
	rubber := event.Match{Stage: "group", Status: "scheduled", TeamMatchID: &tie}
	knockout := event.Match{Stage: "final", Status: "scheduled"}
	if !event.GroupStageFinished([]event.Match{done, rubber, knockout}) {
		t.Error("unplayed rubbers and knockout matches must not count")
	}
	if event.GroupStageFinished([]event.Match{done, pending}) || event.GroupStageFinished([]event.Match{knockout}) {
		t.Error("not finished")
	}
	if !(event.Match{MatchType: "teams"}).IsTeamTie() || (event.Match{MatchType: "teams", TeamMatchID: &tie}).IsTeamTie() {
		t.Error("team tie")
	}
	for kind, want := range map[string]bool{"singles": false, "doubles": true, "mixed_doubles": true, "teams": true} {
		if event.PlaysAsTeams(kind) != want {
			t.Error(kind)
		}
	}
}
