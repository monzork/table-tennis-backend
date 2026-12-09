package event

import (
	"fmt"
	"slices"
	"testing"
	"time"

	tournamentDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
)

func TestBuildBoardCards(t *testing.T) {
	p1 := &playerDomain.Player{ID: "p1", FirstName: "Alice", LastName: "Anderson", SinglesElo: 1200}
	p2 := &playerDomain.Player{ID: "p2", FirstName: "Bob", LastName: "Brown", SinglesElo: 1100}
	p3 := &playerDomain.Player{ID: "p3", FirstName: "Carl", LastName: "Clark", SinglesElo: 1000}

	t.Run("classifies existing matches by status and derives group/division names", func(t *testing.T) {
		table := 3
		mScheduled := tournamentDomain.Match{ID: "m1", Status: "scheduled", Stage: "group", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2}}
		mInProgress := tournamentDomain.Match{ID: "m2", Status: "in_progress", Stage: "group", TeamA: []*playerDomain.Player{p2}, TeamB: []*playerDomain.Player{p3}, TableNumber: &table}
		mFinished := tournamentDomain.Match{ID: "m3", Status: "finished", Stage: "group", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p3}}
		mSub := tournamentDomain.Match{ID: "m4", Status: "scheduled", TeamMatchID: strPtr("parent1")}

		ev := &tournamentDomain.Event{
			ID:            "t1",
			Type:          "singles",
			EventCategory: "open",
			Format:        "elimination",
			Participants:  []*playerDomain.Player{p1, p2, p3},
			Groups: []tournamentDomain.Group{
				{ID: "g1", Name: "Open Bracket - Group A", Players: []*playerDomain.Player{p1, p2, p3}},
			},
			Matches: []tournamentDomain.Match{mScheduled, mInProgress, mFinished, mSub},
		}

		scheduled, inProgress, finished := BuildBoardCards(ev, nil)

		foundReal := false
		for _, c := range scheduled {
			if c.MatchID == "m1" {
				foundReal = true
			}
			if c.MatchID == "m4" {
				t.Errorf("expected sub-match m4 to be excluded from scheduled cards")
			}
		}
		if !foundReal {
			t.Errorf("expected the real scheduled match m1 to be present, got %+v", scheduled)
		}
		if len(inProgress) != 1 {
			t.Fatalf("expected 1 in-progress card, got %d", len(inProgress))
		}
		if len(finished) != 1 {
			t.Fatalf("expected 1 finished card, got %d", len(finished))
		}
		if inProgress[0].GroupName != "Group A" {
			t.Errorf("expected group name 'Group A', got %q", inProgress[0].GroupName)
		}
	})

	t.Run("marks in-match players on virtual scheduled cards and assigns queue position", func(t *testing.T) {
		table := 1
		mInProgress := tournamentDomain.Match{
			ID: "m1", Status: "in_progress", Stage: "group",
			TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2}, TableNumber: &table,
		}
		ev := &tournamentDomain.Event{
			ID:            "t1",
			Type:          "singles",
			EventCategory: "open",
			Format:        "round_robin",
			Participants:  []*playerDomain.Player{p1, p2, p3},
			Matches:       []tournamentDomain.Match{mInProgress},
		}

		scheduled, inProgress, _ := BuildBoardCards(ev, nil)
		if len(inProgress) != 1 {
			t.Fatalf("expected 1 in-progress card, got %d", len(inProgress))
		}
		// p3 should have a virtual scheduled match against either p1 or p2 via round robin
		foundInMatchFlag := false
		for _, c := range scheduled {
			if c.P1InMatch || c.P2InMatch {
				foundInMatchFlag = true
			}
			if c.QueuePosition == 0 {
				t.Errorf("expected non-zero queue position for scheduled card %+v", c)
			}
		}
		if !foundInMatchFlag {
			t.Errorf("expected at least one scheduled card involving an in-match player to be flagged")
		}
	})

	t.Run("real matches carry projected Elo deltas and a pending-proposal flag", func(t *testing.T) {
		proposerID := "p1"
		mScheduled := tournamentDomain.Match{ID: "m1", Status: "scheduled", Stage: "group", MatchType: "singles", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2}}
		mInProgress := tournamentDomain.Match{ID: "m2", Status: "in_progress", Stage: "group", MatchType: "singles", TeamA: []*playerDomain.Player{p2}, TeamB: []*playerDomain.Player{p3}, ProposedByPlayerID: &proposerID}

		ev := &tournamentDomain.Event{
			ID:            "t1",
			Type:          "singles",
			EventCategory: "open",
			Format:        "elimination",
			Participants:  []*playerDomain.Player{p1, p2, p3},
			Matches:       []tournamentDomain.Match{mScheduled, mInProgress},
		}

		scheduled, inProgress, _ := BuildBoardCards(ev, nil)

		var sc *BoardCard
		for i := range scheduled {
			if scheduled[i].MatchID == "m1" {
				sc = &scheduled[i]
			}
		}
		if sc == nil {
			t.Fatalf("expected to find the real scheduled match m1, got %+v", scheduled)
		}
		if sc.ProjectedEloWinA == nil || sc.ProjectedEloLossA == nil || sc.ProjectedEloWinB == nil || sc.ProjectedEloLossB == nil {
			t.Errorf("expected all 4 projected Elo fields set for a real 1v1 match, got %+v", sc)
		}
		if sc.HasProposal {
			t.Errorf("expected no proposal flag on m1, got true")
		}

		if len(inProgress) != 1 {
			t.Fatalf("expected 1 in-progress card, got %d", len(inProgress))
		}
		if !inProgress[0].HasProposal {
			t.Errorf("expected HasProposal true for m2 (has ProposedByPlayerID), got false")
		}
	})

	t.Run("finished match previews Elo when the real delta isn't applied yet, and prefers the real one once it is", func(t *testing.T) {
		mNoRealDelta := tournamentDomain.Match{
			ID: "m1", Status: "finished", Stage: "final", MatchType: "singles", WinnerTeam: "A",
			TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
		}
		realDelta := 9.5
		mWithRealDelta := tournamentDomain.Match{
			ID: "m2", Status: "finished", Stage: "final", MatchType: "singles", WinnerTeam: "A",
			TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
			EloDeltaA: &realDelta,
		}
		ev := &tournamentDomain.Event{
			ID: "t1", Type: "singles", EventCategory: "open", Format: "elimination",
			Participants: []*playerDomain.Player{p1, p2},
			Matches:      []tournamentDomain.Match{mNoRealDelta, mWithRealDelta},
		}

		_, _, finished := BuildBoardCards(ev, nil)

		var noRealCard, withRealCard *BoardCard
		for i := range finished {
			switch finished[i].MatchID {
			case "m1":
				noRealCard = &finished[i]
			case "m2":
				withRealCard = &finished[i]
			}
		}
		if noRealCard == nil || withRealCard == nil {
			t.Fatalf("expected both finished cards, got %+v", finished)
		}
		if noRealCard.EloDeltaA == nil || !noRealCard.EloDeltaIsPreview {
			t.Errorf("expected m1 to carry a preview delta, got %+v", noRealCard)
		}
		if withRealCard.EloDeltaA == nil || *withRealCard.EloDeltaA != realDelta || withRealCard.EloDeltaIsPreview {
			t.Errorf("expected m2 to carry the real delta (not a preview), got %+v", withRealCard)
		}
	})

	t.Run("no Elo preview for a forfeit -- forfeits never affect Elo", func(t *testing.T) {
		mForfeit := tournamentDomain.Match{
			ID: "m1", Status: "finished", Stage: "final", MatchType: "singles", WinnerTeam: "A", IsForfeit: true,
			TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
		}
		ev := &tournamentDomain.Event{
			ID: "t1", Type: "singles", EventCategory: "open", Format: "elimination",
			Participants: []*playerDomain.Player{p1, p2},
			Matches:      []tournamentDomain.Match{mForfeit},
		}

		_, _, finished := BuildBoardCards(ev, nil)
		if len(finished) != 1 {
			t.Fatalf("expected 1 finished card, got %d", len(finished))
		}
		if finished[0].EloDeltaA != nil || finished[0].EloDeltaIsPreview {
			t.Errorf("expected no Elo delta/preview for a forfeit, got %+v", finished[0])
		}
	})

	t.Run("no preview for a legacy match in an already-finished event with no recorded delta", func(t *testing.T) {
		mLegacy := tournamentDomain.Match{
			ID: "m1", Status: "finished", Stage: "final", MatchType: "singles", WinnerTeam: "A",
			TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2},
		}
		ev := &tournamentDomain.Event{
			ID: "t1", Type: "singles", EventCategory: "open", Format: "elimination", Status: "finished",
			Participants: []*playerDomain.Player{p1, p2},
			Matches:      []tournamentDomain.Match{mLegacy},
		}

		_, _, finished := BuildBoardCards(ev, nil)
		if len(finished) != 1 {
			t.Fatalf("expected 1 finished card, got %d", len(finished))
		}
		if finished[0].EloDeltaA != nil || finished[0].EloDeltaIsPreview {
			t.Errorf("expected no Elo delta/preview for a legacy match in a finished event, got %+v", finished[0])
		}
	})
}

func TestBoardFilter(t *testing.T) {
	tbl := func(n int) *int { return &n }
	cards := []BoardCard{
		{PlayerAName: "Alice Anderson", PlayerBName: "Bob Brown", GroupName: "Group A", DivisionName: "Open", Category: "men", Stage: "group", TableNumber: tbl(2)},
		{PlayerAName: "Carl Clark", PlayerBName: "Dave Davis", GroupName: "Group B", DivisionName: "First", Category: "women", Stage: "final", P1InMatch: true},
	}
	cases := []struct {
		name string
		f    BoardFilter
		want []string // player A of each card kept
	}{
		{"no filters keeps all", BoardFilter{}, []string{"Alice Anderson", "Carl Clark"}},
		{"search on player", BoardFilter{Query: "ALICE"}, []string{"Alice Anderson"}},
		{"search on group", BoardFilter{Query: "group b"}, []string{"Carl Clark"}},
		{"division", BoardFilter{Divisions: []string{"First"}}, []string{"Carl Clark"}},
		{"category", BoardFilter{Categories: []string{"women"}}, []string{"Carl Clark"}},
		{"stage", BoardFilter{Stages: []string{"group"}}, []string{"Alice Anderson"}},
		{"table", BoardFilter{Table: 2}, []string{"Alice Anderson"}},
		{"free players only", BoardFilter{FreeOnly: true}, []string{"Alice Anderson"}},
		{"all must match", BoardFilter{Query: "alice", Divisions: []string{"First"}}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, c := range tc.f.Filter(cards) {
				got = append(got, c.PlayerAName)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBoardFilterRecent(t *testing.T) {
	at := func(m int) *time.Time { d := time.Date(2026, 1, 1, 0, m, 0, 0, time.UTC); return &d }
	var finished []BoardCard
	for i := 0; i < FinishedLimit+5; i++ {
		finished = append(finished, BoardCard{MatchID: fmt.Sprint(i), UpdatedAt: at(i)})
	}
	finished = append(finished, BoardCard{MatchID: "undated"})

	got := BoardFilter{}.Recent(finished)
	if len(got) != FinishedLimit || got[0].MatchID != fmt.Sprint(FinishedLimit+4) {
		t.Fatalf("want the latest %d first, got %d starting %q", FinishedLimit, len(got), got[0].MatchID)
	}
	if all := (BoardFilter{ShowAll: true}).Recent(finished); len(all) != len(finished) || all[len(all)-1].MatchID != "undated" {
		t.Fatalf("ShowAll must list every match, undated last; got %d", len(all))
	}
	if narrowed := (BoardFilter{Query: "x"}).Recent(finished); len(narrowed) != len(finished) {
		t.Fatalf("a narrowing filter must not hide hits, got %d", len(narrowed))
	}
}

func TestBoardLabels(t *testing.T) {
	a := &playerDomain.Player{FirstName: "Ana", SecondName: "Maria", LastName: "Lopez", SecondLastName: "Diaz"}
	b := &playerDomain.Player{FirstName: "Bo", LastName: "Chan"}
	if got := teamLabel([]*playerDomain.Player{a, b}); got != "Ana Maria Lopez Diaz / Bo Chan" {
		t.Fatalf("a pair is named in full, got %q", got)
	}
	if teamLabel(nil) != "TBD" {
		t.Fatal("an empty side is TBD")
	}
	if shortGroupName("Open - Group A") != "Group A" || shortGroupName("Group A") != "Group A" {
		t.Fatal("the division prefix is dropped from group names")
	}
}

func TestWithMatches(t *testing.T) {
	two := 2
	tables := WithMatches([]TableVM{{Number: 1}, {Number: 2}}, []BoardCard{{MatchID: "m", TableNumber: &two}})
	if tables[0].Match != nil || tables[1].Match == nil || tables[1].Match.MatchID != "m" {
		t.Fatalf("only table 2 has a match, got %+v", tables)
	}
}

func TestBuildTableVMs(t *testing.T) {
	t.Run("nil event returns nil", func(t *testing.T) {
		if got := BuildTableVMs(nil, "", nil); got != nil {
			t.Errorf("expected nil, got %v", got)
		}
	})

	t.Run("zero tables returns nil", func(t *testing.T) {
		ev := &tournamentDomain.Event{NumTables: 0}
		if got := BuildTableVMs(ev, "", nil); got != nil {
			t.Errorf("expected nil, got %v", got)
		}
	})

	t.Run("marks in-progress tables used, excludes given match, includes global occupied", func(t *testing.T) {
		table1 := 1
		table2 := 2
		ev := &tournamentDomain.Event{
			NumTables: 3,
			Matches: []tournamentDomain.Match{
				{ID: "m1", Status: "in_progress", TableNumber: &table1},
				{ID: "m2", Status: "in_progress", TableNumber: &table2},
			},
		}
		got := BuildTableVMs(ev, "m2", []int{3})
		if len(got) != 3 {
			t.Fatalf("expected 3 tables, got %d", len(got))
		}
		if !got[0].IsUsed {
			t.Errorf("expected table 1 to be used")
		}
		if got[1].IsUsed {
			t.Errorf("expected table 2 to be free (excluded match)")
		}
		if !got[2].IsUsed {
			t.Errorf("expected table 3 to be used (globally occupied)")
		}
	})
}

func TestBuildEventTableVMs(t *testing.T) {
	t.Run("zero or negative tables returns nil", func(t *testing.T) {
		if got := BuildEventTables(0, nil); got != nil {
			t.Errorf("expected nil, got %v", got)
		}
	})

	t.Run("marks occupied tables from in-progress cards", func(t *testing.T) {
		table1 := 2
		cards := []BoardCard{{TableNumber: &table1}}
		got := BuildEventTables(3, cards)
		if len(got) != 3 {
			t.Fatalf("expected 3 tables, got %d", len(got))
		}
		if !got[1].IsUsed {
			t.Errorf("expected table 2 to be used")
		}
		if got[0].IsUsed || got[2].IsUsed {
			t.Errorf("expected tables 1 and 3 to be free")
		}
	})
}

func TestSortBoardCards(t *testing.T) {
	cards := []BoardCard{
		{PlayerAName: "Zoe"},
		{PlayerAName: "Alice"},
		{PlayerAName: "Mike"},
	}
	SortBoardCards(cards)
	if cards[0].PlayerAName != "Alice" || cards[1].PlayerAName != "Mike" || cards[2].PlayerAName != "Zoe" {
		t.Errorf("expected alphabetical order, got %+v", cards)
	}
}

func strPtr(s string) *string { return &s }

func TestSubMatchCards_OrderedAndScoped(t *testing.T) {
	parent, other := "p1", "p2"
	ms := []tournamentDomain.Match{
		{ID: "b", TeamMatchID: &parent, RoundNumber: 2, Status: "scheduled"},
		{ID: "a", TeamMatchID: &parent, RoundNumber: 1, Status: "finished"},
		{ID: "x", TeamMatchID: &other, RoundNumber: 1},
		{ID: "top"},
	}
	got := subMatchCards(ms, parent, func([]*playerDomain.Player) string { return "n" })
	if len(got) != 2 || got[0].Number != 1 || got[0].Status != "finished" || got[1].Number != 2 {
		t.Fatalf("unexpected sub-match cards: %+v", got)
	}
}

func TestBuildBoardCards_TeamsPlaceholderSubMatches(t *testing.T) {
	a := &playerDomain.Player{ID: "ta", FirstName: "UNAN"}
	b := &playerDomain.Player{ID: "tb", FirstName: "UAM"}
	ev := &tournamentDomain.Event{Type: "teams", TeamFormat: "corbillon", Matches: []tournamentDomain.Match{
		{ID: "m1", MatchType: "teams", Status: "scheduled", Stage: "group", TeamA: []*playerDomain.Player{a}, TeamB: []*playerDomain.Player{b}},
	}}
	scheduled, _, _ := BuildBoardCards(ev, nil)
	if len(scheduled) != 1 || len(scheduled[0].SubMatches) != 5 || scheduled[0].SubMatches[4].Number != 5 || !scheduled[0].SubMatches[2].IsDoubles || scheduled[0].SubMatches[0].IsDoubles {
		t.Fatalf("expected 5 placeholder rubbers, got %+v", scheduled)
	}
}

func TestPlaceholderSubMatches_DoublesSlotByFormat(t *testing.T) {
	for format, want := range map[string]int{"": 1, "olympic": 1, "corbillon": 3, "swaythling": 0} {
		for _, s := range placeholderSubMatches(format) {
			if s.IsDoubles != (s.Number == want) {
				t.Errorf("%q: rubber %d IsDoubles=%v", format, s.Number, s.IsDoubles)
			}
		}
	}
}

func TestBuildBoardCards_SkipEloHidesEloEstimates(t *testing.T) {
	a := &playerDomain.Player{ID: "a", FirstName: "A", LastName: "A", SinglesElo: 1200}
	b := &playerDomain.Player{ID: "b", FirstName: "B", LastName: "B", SinglesElo: 1100}
	ev := &tournamentDomain.Event{Type: "singles", SkipElo: true, Matches: []tournamentDomain.Match{
		{ID: "m", MatchType: "singles", Status: "finished", WinnerTeam: "A", Stage: "group", TeamA: []*playerDomain.Player{a}, TeamB: []*playerDomain.Player{b}},
	}}
	_, _, finished := BuildBoardCards(ev, nil)
	c := finished[0]
	if c.ProjectedEloWinA != nil || c.ProjectedEloLossB != nil || c.EloDeltaA != nil || c.EloDeltaIsPreview {
		t.Fatalf("skip-elo event must not show Elo estimates: %+v", c)
	}
}

func TestBuildBoardCards_RestPeriod(t *testing.T) {
	p1 := &playerDomain.Player{ID: "p1", FirstName: "A", LastName: "A"}
	p2 := &playerDomain.Player{ID: "p2", FirstName: "B", LastName: "B"}
	p3 := &playerDomain.Player{ID: "p3", FirstName: "C", LastName: "C"}
	p4 := &playerDomain.Player{ID: "p4", FirstName: "D", LastName: "D"}
	p5 := &playerDomain.Player{ID: "p5", FirstName: "E", LastName: "E"}
	ago := time.Now().Add(-5 * time.Minute)

	est := func(finished tournamentDomain.Match) map[string]*time.Time {
		ev := &tournamentDomain.Event{Type: "singles", Matches: []tournamentDomain.Match{
			finished,
			{ID: "next", Status: "scheduled", Stage: "group", TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p3}},
			{ID: "fresh", Status: "scheduled", Stage: "group", TeamA: []*playerDomain.Player{p4}, TeamB: []*playerDomain.Player{p5}},
		}}
		sched, _, _ := BuildBoardCards(ev, nil)
		out := map[string]*time.Time{}
		for _, c := range sched {
			out[c.MatchID] = c.EstimatedStartTime
		}
		return out
	}

	// Played match ended 5 min ago -> p1 rests until 10 min from now.
	got := est(tournamentDomain.Match{ID: "done", Status: "finished", Stage: "group", UpdatedAt: &ago,
		TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2}})
	if d := time.Until(*got["next"]); d < 9*time.Minute || d > 11*time.Minute {
		t.Errorf("expected ~10m rest left for p1, got %v", d)
	}

	// A walkover is not played: no rest, so the match can start right away.
	got = est(tournamentDomain.Match{ID: "done", Status: "finished", IsForfeit: true, Stage: "group", UpdatedAt: &ago,
		TeamA: []*playerDomain.Player{p1}, TeamB: []*playerDomain.Player{p2}})
	if d := time.Until(*got["next"]); d > time.Minute {
		t.Errorf("walkover must not impose rest, got %v", d)
	}
}

func TestMarkNextUp(t *testing.T) {
	now := time.Now()
	later := now.Add(10 * time.Minute)
	cards := []BoardCard{
		{P1Id: "a", P2Id: "b", P1InMatch: true},            // a is playing
		{P1Id: "c", P2Id: "d", EstimatedStartTime: &later}, // still resting
		{P1Id: "", P2Id: "e"},                              // opponent not decided
		{P1Id: "f", P2Id: "g"},
		{P1Id: "h", P2Id: "i"},
	}
	MarkNextUp(cards, now)
	for i, want := range []bool{false, false, false, true, false} {
		if cards[i].NextUp != want {
			t.Errorf("card %d NextUp = %v, want %v", i, cards[i].NextUp, want)
		}
	}
	if FirstFreeTable([]TableVM{{Number: 1, IsUsed: true}, {Number: 2}, {Number: 3}}) != 2 || FirstFreeTable([]TableVM{{Number: 1, IsUsed: true}}) != 0 {
		t.Error("FirstFreeTable must be the lowest free number, 0 when none")
	}
}

func TestMarkWaiting(t *testing.T) {
	at := func(m int) *time.Time { d := time.Date(2026, 1, 1, 10, m, 0, 0, time.UTC); return &d }
	a, b, c := &playerDomain.Player{ID: "a"}, &playerDomain.Player{ID: "b"}, &playerDomain.Player{ID: "c"}
	matches := []tournamentDomain.Match{
		{Status: tournamentDomain.StatusFinished, TeamA: []*playerDomain.Player{a}, TeamB: []*playerDomain.Player{b}, UpdatedAt: at(5)},
		{Status: tournamentDomain.StatusFinished, TeamA: []*playerDomain.Player{a}, TeamB: []*playerDomain.Player{c}, UpdatedAt: at(20)},
		{Status: tournamentDomain.StatusInProgress, TeamA: []*playerDomain.Player{b}, TeamB: []*playerDomain.Player{c}, UpdatedAt: at(50)},
	}
	cards := []BoardCard{{P1Id: "a", P2Id: "b"}, {P1Id: "a", P2Id: "d"}, {P1Id: "b", P2Id: "c", P1InMatch: true}, {P1Id: "d", P2Id: "e"}}
	markWaiting(matches, cards)
	if w := cards[0].WaitingSince; w == nil || !w.Equal(*at(5)) {
		t.Errorf("the longest-idle player sets the wait: a played last at :20, b at :05; got %v", w)
	}
	if w := cards[1].WaitingSince; w == nil || !w.Equal(*at(20)) {
		t.Errorf("a player who has not played does not count: got %v", w)
	}
	if w := cards[2].WaitingSince; w == nil || !w.Equal(*at(20)) {
		t.Errorf("a player already playing is not waiting; c last finished at :20, got %v", w)
	}
	if cards[3].WaitingSince != nil {
		t.Error("nobody who has played, so no wait")
	}
}

// Scheduled, in-progress and finished cards name players the same way, in full.
func TestBoardCardsNameEveryStatusInFull(t *testing.T) {
	a := &playerDomain.Player{ID: "a", FirstName: "Ana", SecondName: "Maria", LastName: "Lopez", SecondLastName: "Diaz"}
	b := &playerDomain.Player{ID: "b", FirstName: "Bo", SecondName: "Li", LastName: "Chan", SecondLastName: "Wong"}
	table := 1
	e := &tournamentDomain.Event{ID: "e", Type: "singles", Format: "round_robin", Participants: []*playerDomain.Player{a, b}, Matches: []tournamentDomain.Match{
		{ID: "m1", Status: tournamentDomain.StatusInProgress, Stage: "group", TeamA: []*playerDomain.Player{a}, TeamB: []*playerDomain.Player{b}, TableNumber: &table},
		{ID: "m2", Status: tournamentDomain.StatusFinished, Stage: "group", TeamA: []*playerDomain.Player{a}, TeamB: []*playerDomain.Player{b}},
	}}
	_, inProgress, finished := BuildBoardCards(e, nil)
	const wantA, wantB = "Ana Maria Lopez Diaz", "Bo Li Chan Wong"
	for name, cards := range map[string][]BoardCard{"in progress": inProgress, "finished": finished} {
		if len(cards) != 1 || cards[0].PlayerAName != wantA || cards[0].PlayerBName != wantB {
			t.Errorf("%s card must name players in full, got %+v", name, cards)
		}
	}
}
