package event

import (
	"fmt"
	"math/rand/v2"
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/player"
	"testing"
)

type dummyGen struct{}

func (d dummyGen) Generate() string { return "id" }

func TestOpenBracketSnakeSeeder_AssignGroups(t *testing.T) {
	idgen.Register(dummyGen{})
	seeder := &OpenBracketSnakeSeeder{}

	// Format not matching
	ev := &Event{Format: "unsupported"}
	if err := seeder.AssignGroups(ev); err != nil {
		t.Errorf("Expected no error")
	}

	// No participants
	ev.Format = "groups_elimination"
	if err := seeder.AssignGroups(ev); err != nil {
		t.Errorf("Expected no error")
	}

	p1 := &player.Player{ID: "1", FirstName: "A", SinglesElo: 1500}
	p2 := &player.Player{ID: "2", FirstName: "B", SinglesElo: 1400}
	p3 := &player.Player{ID: "3", FirstName: "C", SinglesElo: 1300}
	p4 := &player.Player{ID: "4", FirstName: "D", SinglesElo: 1200}

	ev.Participants = []*player.Player{p4, p3, p2, p1}

	if err := seeder.AssignGroups(ev); err != nil {
		t.Errorf("Expected no error")
	}
	if len(ev.Groups) != 1 {
		t.Fatalf("Expected 1 group, got %d", len(ev.Groups))
	}

	// Round robin single group
	ev.Format = "round_robin"
	if err := seeder.AssignGroups(ev); err != nil {
		t.Errorf("Expected no error")
	}
	if len(ev.Groups) != 1 {
		t.Fatalf("Expected 1 group, got %d", len(ev.Groups))
	}

	// Elimination: single bracket-draw group
	ev.Format = "elimination"
	if err := seeder.AssignGroups(ev); err != nil {
		t.Errorf("Expected no error")
	}
	if len(ev.Groups) != 1 || ev.Groups[0].Name != "Bracket Draw" {
		t.Fatalf("Expected 1 Bracket Draw group, got %+v", ev.Groups)
	}

	// single_division_multiple_brackets: numbered groups via n/4 heuristic
	ev.Format = "single_division_multiple_brackets"
	if err := seeder.AssignGroups(ev); err != nil {
		t.Errorf("Expected no error")
	}
	if len(ev.Groups) != 1 {
		t.Fatalf("Expected 1 group for 4 participants, got %d", len(ev.Groups))
	}
}

func TestOpenBracketSnakeSeeder_AssignGroups_Teams(t *testing.T) {
	idgen.Register(dummyGen{})
	seeder := &OpenBracketSnakeSeeder{}
	team1, _ := NewTeam("t1", "tourn1", "Team One")
	team1.Players = []*player.Player{{SinglesElo: 1500}}
	team2, _ := NewTeam("t2", "tourn1", "Team Two")
	team2.Players = []*player.Player{{SinglesElo: 1400}}

	ev := &Event{
		Format: "groups_elimination",
		Type:   "teams",
		Teams:  []*Team{team1, team2},
	}
	if err := seeder.AssignGroups(ev); err != nil {
		t.Errorf("Expected no error, got %v", err)
	}
	if len(ev.Groups) != 1 {
		t.Fatalf("Expected 1 group, got %d", len(ev.Groups))
	}
}

func TestOpenBracketSnakeSeeder_AssignGroups_GroupCountOverride(t *testing.T) {
	idgen.Register(dummyGen{})
	seeder := &OpenBracketSnakeSeeder{}
	players := []*player.Player{}
	for i := 0; i < 8; i++ {
		players = append(players, &player.Player{ID: string(rune('a' + i)), SinglesElo: int16(1500 - i*10)})
	}

	// Explicit override takes precedence over the groups-of-4 default.
	ev := &Event{Format: "groups_elimination", Participants: players, GroupCount: 3}
	if err := seeder.AssignGroups(ev); err != nil {
		t.Errorf("Expected no error, got %v", err)
	}
	if len(ev.Groups) != 3 {
		t.Fatalf("Expected 3 groups from override, got %d", len(ev.Groups))
	}
	total := 0
	for _, g := range ev.Groups {
		total += len(g.Players)
	}
	if total != 8 {
		t.Errorf("Expected all 8 players distributed, got %d", total)
	}

	// Override larger than the participant count is clamped to participant count.
	ev2 := &Event{Format: "groups_elimination", Participants: players, GroupCount: 20}
	if err := seeder.AssignGroups(ev2); err != nil {
		t.Errorf("Expected no error, got %v", err)
	}
	if len(ev2.Groups) != len(players) {
		t.Fatalf("Expected %d groups (clamped), got %d", len(players), len(ev2.Groups))
	}
}

func TestOpenBracketSnakeSeeder_AssignGroups_SnakeRows(t *testing.T) {
	idgen.Register(dummyGen{})
	seeder := &OpenBracketSnakeSeeder{}
	players := []*player.Player{}
	for i := 0; i < 8; i++ {
		players = append(players, &player.Player{ID: string(rune('a' + i)), SinglesElo: int16(1500 - i*10)})
	}
	ev := &Event{Format: "groups_elimination", Participants: players}
	if err := seeder.AssignGroups(ev); err != nil {
		t.Errorf("Expected no error, got %v", err)
	}
	if len(ev.Groups) != 2 {
		t.Fatalf("Expected 2 groups for 8 players, got %d", len(ev.Groups))
	}
	total := 0
	for _, g := range ev.Groups {
		total += len(g.Players)
	}
	if total != 8 {
		t.Errorf("Expected all 8 players distributed, got %d", total)
	}
}

func TestOpenBracketSnakeSeeder_AssignGroups_DrawKeepsDepartmentsApart(t *testing.T) {
	idgen.Register(dummyGen{})
	// 16 players, 4 departments of 4 each, listed strongest first.
	departments := []string{"Managua", "León", "Masaya", "Granada"}
	var players []*player.Player
	for i := 0; i < 16; i++ {
		players = append(players, &player.Player{ID: string(rune('a' + i)), SinglesElo: int16(1500 - i*10), Department: departments[(i/2)%4]})
	}

	draws := map[string]bool{}
	for run := 0; run < 50; run++ {
		ev := &Event{Format: "groups_elimination", Participants: players}
		if err := (&OpenBracketSnakeSeeder{}).AssignGroups(ev); err != nil {
			t.Fatal(err)
		}
		layout := ""
		for i, g := range ev.Groups {
			if g.Players[0].ID != players[i].ID {
				t.Fatalf("group %d must be headed by seed %d, got %s", i, i+1, g.Players[0].ID)
			}
			seen := map[string]bool{}
			for pot, p := range g.Players {
				if seen[p.Department] {
					t.Fatalf("two players from %s in one group", p.Department)
				}
				seen[p.Department] = true
				if seed := int(p.ID[0] - 'a'); seed/4 != pot {
					t.Fatalf("seed %d drawn from the wrong pot %d", seed+1, pot)
				}
				layout += p.ID
			}
		}
		draws[layout] = true
	}
	if len(draws) < 2 {
		t.Error("expected the draw to vary between runs")
	}
}

func TestDrawGroups_UnavoidableClashIsSpread(t *testing.T) {
	var units []*player.Player
	departments := map[string][]string{}
	for i := 0; i < 6; i++ {
		id := string(rune('a' + i))
		units = append(units, &player.Player{ID: id})
		departments[id] = []string{" managua "}
	}
	for _, g := range drawGroups(rand.New(rand.NewPCG(1, 2)), units, departments, 2) {
		if len(g) != 3 {
			t.Fatalf("expected groups of 3, got %d", len(g))
		}
	}
}

func TestSwapAwayClashes_MovesAcrossPotsButNotHeads(t *testing.T) {
	unit := func(id string) *player.Player { return &player.Player{ID: id} }
	departments := map[string][]string{"h1": {"Carazo"}, "h2": {"León"}, "p1": {"Carazo"}, "p2": {"Masaya"}}
	groups := [][]*player.Player{{unit("h1"), unit("p1")}, {unit("h2"), unit("p2")}}

	if removed := swapAwayClashes(departments, groups); removed != 1 {
		t.Fatalf("expected 1 clash removed, got %d", removed)
	}
	if groups[0][0].ID != "h1" || groups[1][0].ID != "h2" || groups[0][1].ID != "p2" || groups[1][1].ID != "p1" {
		t.Fatalf("expected p1/p2 swapped with heads untouched, got %s%s %s%s", groups[0][0].ID, groups[0][1].ID, groups[1][0].ID, groups[1][1].ID)
	}
}

func seededEvent(ids ...string) *Event {
	e := &Event{ID: "e", Format: "groups_elimination", Type: "singles", GroupCount: 2}
	for _, id := range ids {
		e.Participants = append(e.Participants, &player.Player{ID: id, SinglesElo: 1500, Department: id[:1]})
	}
	return e
}

func groupIDs(e *Event) [][]string {
	var out [][]string
	for _, g := range e.Groups {
		var ids []string
		for _, p := range g.Players {
			ids = append(ids, p.ID)
		}
		out = append(out, ids)
	}
	return out
}

func TestSeeder_ReproducibleAndOrderIndependent(t *testing.T) {
	idgen.Register(dummyGen{})
	run := func(ids ...string) [][]string {
		e := seededEvent(ids...)
		if err := (&OpenBracketSnakeSeeder{Rand: rand.New(rand.NewPCG(7, 9))}).AssignGroups(e); err != nil {
			t.Fatal(err)
		}
		return groupIDs(e)
	}
	a := run("a1", "b1", "c1", "d1", "e1", "f1")
	b := run("a1", "b1", "c1", "d1", "e1", "f1")
	c := run("f1", "e1", "d1", "c1", "b1", "a1") // all tied on Elo: ID breaks ties
	if fmt.Sprint(a) != fmt.Sprint(b) {
		t.Errorf("same seed differs: %v vs %v", a, b)
	}
	if fmt.Sprint(a) != fmt.Sprint(c) {
		t.Errorf("tied Elo made the draw depend on input order: %v vs %v", a, c)
	}
	if a[0][0] != "a1" || a[1][0] != "b1" {
		t.Errorf("ties should seed by ID, heads = %v", a)
	}
}

func TestDrawGroups_InfeasibleLayoutTerminates(t *testing.T) {
	// 4 players from one department, 2 groups: clashes are unavoidable.
	var units []*player.Player
	deps := map[string][]string{}
	for _, id := range []string{"a", "b", "c", "d"} {
		units = append(units, &player.Player{ID: id})
		deps[id] = []string{"X"}
	}
	groups := drawGroups(rand.New(rand.NewPCG(3, 4)), units, deps, 2)
	if len(groups) != 2 || len(groups[0])+len(groups[1]) != 4 {
		t.Fatalf("want a full draw, got %v", groups)
	}
}
