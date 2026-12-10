package event

import (
	"math"
	"testing"
	"time"

	"table-tennis-backend/internal/domain/player"
)

func groupMatch(winner string, forfeit bool, a, b *player.Player, sets []MatchSet) Match {
	return Match{Status: StatusFinished, Stage: "group", WinnerTeam: winner, IsForfeit: forfeit,
		TeamA: []*player.Player{a}, TeamB: []*player.Player{b}, Sets: sets}
}

// Groups are ranked on ITTF match points (2 per win, 1 per played loss, 0 per
// walkover loss), not on wins alone.
func TestBuildStandings_RanksOnMatchPoints(t *testing.T) {
	p1 := &player.Player{ID: "p1", SinglesElo: 1000}
	p2 := &player.Player{ID: "p2", SinglesElo: 1000}
	p3 := &player.Player{ID: "p3", SinglesElo: 1000}
	p4 := &player.Player{ID: "p4", SinglesElo: 1000}
	matches := []Match{
		groupMatch("A", false, p1, p2, winSets(3, 0)), // p1 wins one, plays two losses: 4 points
		groupMatch("B", false, p1, p3, winSets(0, 3)),
		groupMatch("B", false, p1, p4, winSets(0, 3)),
		groupMatch("A", false, p2, p3, winSets(3, 0)), // p2 wins one, loses one played and one by walkover: 3 points
		groupMatch("B", true, p2, p4, nil),
		groupMatch("B", false, p3, p4, winSets(0, 3)),
	}
	// p3 also wins one (against p1) and loses two played matches: 4 points, level with p1.
	got := BuildStandings([]*player.Player{p1, p2, p3, p4}, matches)
	order := []string{got[0].Player.ID, got[1].Player.ID, got[2].Player.ID, got[3].Player.ID}
	// p4: 3 wins = 6. p1 and p3: 1 win + 2 played losses = 4 each, p3 beat p1.
	// p2: 1 win + 1 played loss + 1 walkover loss = 3.
	want := []string{"p4", "p3", "p1", "p2"}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order %v, want %v", order, want)
		}
	}
	if got[0].MatchPoints != 6 || got[1].MatchPoints != 4 || got[3].MatchPoints != 3 {
		t.Errorf("unexpected match points: %d %d %d", got[0].MatchPoints, got[1].MatchPoints, got[3].MatchPoints)
	}
}

// A finished match without a winner is not credited to side B (or anyone).
func TestBuildStandings_IgnoresFinishedMatchWithoutWinner(t *testing.T) {
	p1 := &player.Player{ID: "p1"}
	p2 := &player.Player{ID: "p2"}
	got := BuildStandings([]*player.Player{p1, p2}, []Match{groupMatch("", false, p1, p2, nil)})
	for _, s := range got {
		if s.Played != 0 || s.Wins != 0 || s.Losses != 0 || s.MatchPoints != 0 {
			t.Errorf("%s was credited a match with no winner: %+v", s.Player.ID, s)
		}
	}
}

// Players who never lose a set have an infinite set ratio; two of them are
// level, not separated by how many sets they won.
func TestRatioInfinityIsLevel(t *testing.T) {
	if !sameValue(ratio(9, 0), ratio(3, 0)) {
		t.Error("two infinite ratios must be equal")
	}
	if sameValue(ratio(9, 0), ratio(1000, 1)) || ratio(0, 0) != 0 || ratio(9, 0) <= ratio(1000, 1) || !math.IsInf(ratio(1, 0), 1) {
		t.Error("infinity must outrank every finite ratio, and no play is 0")
	}
}

// A four-way cycle where everyone beat someone 3-0 and lost to someone else
// 0-3 is level on sets; the tie must fall through to points.
func TestResolveTies_FallsThroughToPointRatio(t *testing.T) {
	p1 := &player.Player{ID: "p1", SinglesElo: 1000}
	p2 := &player.Player{ID: "p2", SinglesElo: 1000}
	p3 := &player.Player{ID: "p3", SinglesElo: 1000}
	set := func(a, b int) []MatchSet {
		return []MatchSet{{Number: 1, ScoreA: a, ScoreB: b}, {Number: 2, ScoreA: a, ScoreB: b}}
	}
	// p1>p2, p2>p3, p3>p1, every match 2-0 in sets, but p2 wins by the widest margin.
	matches := []Match{
		groupMatch("A", false, p1, p2, set(11, 9)),
		groupMatch("A", false, p2, p3, set(11, 2)),
		groupMatch("A", false, p3, p1, set(11, 9)),
	}
	got := BuildStandings([]*player.Player{p1, p2, p3}, matches)
	if got[0].Player.ID != "p2" {
		t.Errorf("expected p2 ahead on point ratio, got %s", got[0].Player.ID)
	}
}

// Sets are counted by the stage rule's points and margin, not a hard-coded 11/2.
func TestMatchScore_UsesConfiguredStageRule(t *testing.T) {
	sets := []MatchSet{{Number: 1, ScoreA: 11, ScoreB: 5}, {Number: 2, ScoreA: 21, ScoreB: 15}}
	m := Match{Sets: sets}
	if m.ScoreA() != 2 || m.ScoreB() != 0 {
		t.Fatalf("default rule: got %d-%d", m.ScoreA(), m.ScoreB())
	}
	m.SetRule = &StageRule{PointsToWin: 21, PointsMargin: 2}
	if m.ScoreA() != 1 || m.ScoreB() != 0 {
		t.Errorf("21-point rule: the 11-5 set is incomplete, got %d-%d", m.ScoreA(), m.ScoreB())
	}
	m.SetRule = &StageRule{PointsToWin: 11, PointsMargin: 1}
	m.Sets = []MatchSet{{Number: 1, ScoreA: 11, ScoreB: 10}}
	if m.ScoreA() != 1 {
		t.Errorf("a margin of 1 lets 11-10 count, got %d", m.ScoreA())
	}
	m.SetRule, m.ProposedSets = &StageRule{PointsToWin: 21, PointsMargin: 2}, []MatchSet{{ScoreA: 11, ScoreB: 5}}
	if m.ProposedWinner() != "" {
		t.Error("proposed sets must follow the same rule")
	}
}

func TestAttachStageRules(t *testing.T) {
	ev := &Event{StageRules: []StageRule{{Stage: "final", BestOf: 7, PointsToWin: 21, PointsMargin: 2}},
		Matches: []Match{{Stage: "final"}, {Stage: "group"}}}
	ev.AttachStageRules()
	if ev.Matches[0].SetRule.PointsToWin != 21 || ev.Matches[1].SetRule.PointsToWin != 11 {
		t.Errorf("rules not attached by stage: %+v %+v", ev.Matches[0].SetRule, ev.Matches[1].SetRule)
	}
}

func TestUnassignPlayer(t *testing.T) {
	a, b, c := &player.Player{ID: "a"}, &player.Player{ID: "b"}, &player.Player{ID: "c"}
	ev := &Event{Groups: []Group{{ID: "g1", Players: []*player.Player{a, b}}, {ID: "g2", Players: []*player.Player{c}}}}
	if err := ev.UnassignPlayer("a"); err != nil {
		t.Fatal(err)
	}
	if len(ev.Groups[0].Players) != 1 || ev.Groups[0].Players[0].ID != "b" || len(ev.Groups[1].Players) != 1 {
		t.Errorf("only a should leave g1: %+v", ev.Groups)
	}
	if err := ev.UnassignPlayer("a"); err == nil {
		t.Error("unassigning someone in no group should fail")
	}
	if err := ev.UnassignPlayer("c"); err != nil || len(ev.Groups[1].Players) != 0 {
		t.Errorf("last player of a group can leave: %v", err)
	}
}

// Only finished matches move ratings: a stale winner on a reset match or a
// double forfeit changes nothing.
func TestRatePeriod_IgnoresUnfinishedMatchesWithAWinner(t *testing.T) {
	mk := func(id string) *player.Player { return &player.Player{ID: id, SinglesElo: 1000, DoublesElo: 1000} }
	a, b := mk("a"), mk("b")
	now := time.Now()
	ev := &Event{ID: "e", Format: "elimination", Participants: []*player.Player{a, b}, Matches: []Match{
		{ID: "reset", MatchType: "singles", Status: StatusScheduled, WinnerTeam: "A", UpdatedAt: &now, TeamA: []*player.Player{a}, TeamB: []*player.Player{b}},
		{ID: "dff", MatchType: "singles", Status: StatusDoubleForfeit, WinnerTeam: "A", UpdatedAt: &now, TeamA: []*player.Player{a}, TeamB: []*player.Player{b}},
	}}
	got := RatePeriod(ev, nil, nil)
	if len(got.MatchDeltas) != 0 || got.Changes["a"].Singles != 0 {
		t.Errorf("unfinished matches must not be rated: %+v", got)
	}
}

// A walkover mid-event: the loser drops, the winner gains nothing.
func TestRatePeriod_WalkoverMidBracketMovesNoWinnerElo(t *testing.T) {
	mk := func(id string) *player.Player { return &player.Player{ID: id, SinglesElo: 1000, DoublesElo: 1000} }
	a, b, c, d := mk("a"), mk("b"), mk("c"), mk("d")
	t1 := time.Now()
	ev := &Event{ID: "e", Format: "elimination", Participants: []*player.Player{a, b, c, d}, Matches: []Match{
		{ID: "sf1", MatchType: "singles", Stage: "group", Status: StatusFinished, WinnerTeam: "A", IsForfeit: true, UpdatedAt: &t1, TeamA: []*player.Player{a}, TeamB: []*player.Player{b}},
		{ID: "sf2", MatchType: "singles", Stage: "group", Status: StatusFinished, WinnerTeam: "A", UpdatedAt: &t1, TeamA: []*player.Player{c}, TeamB: []*player.Player{d}},
	}}
	got := RatePeriod(ev, nil, nil)
	if got.Changes["a"].Singles != 0 || got.Changes["b"].Singles != -16 || got.Changes["c"].Singles != 16 {
		t.Errorf("unexpected changes %+v", got.Changes)
	}
}
