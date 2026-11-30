package player

import "testing"

func TestRosters(t *testing.T) {
	got := Rosters([]*Player{
		{FirstName: "C", Gender: "M", SinglesElo: 1000},
		{FirstName: "B", Gender: "M", SinglesElo: 1500},
		{FirstName: "A", Gender: "M", SinglesElo: 1500},
		{FirstName: "W", Gender: "F", SinglesElo: 900},
	})
	men, women := got[0].Entries, got[1].Entries
	if len(men) != 3 || len(women) != 1 || women[0].Rank != 1 {
		t.Fatalf("unexpected split: %d men, %d women", len(men), len(women))
	}
	if men[0].Player.FirstName != "A" || men[1].Rank != 1 || men[2].Rank != 3 {
		t.Errorf("ties share a rank and sort by name: %s %d %d", men[0].Player.FirstName, men[1].Rank, men[2].Rank)
	}
}
