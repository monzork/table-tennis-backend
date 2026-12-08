package tournament

import (
	"slices"
	"testing"
)

func TestCreateCommandCategories(t *testing.T) {
	got := CreateTournamentCommand{
		Categories: map[Category]CategoryConfig{
			SinglesMen:   {Auto: true, PlayerIDs: []string{"p"}},
			DoublesMixed: {Auto: true},
			TeamsMen:     {Format: "elimination"},
		},
		YouthCategories: []string{"u13"},
	}.categories()

	men, women := got[SinglesMen], got[SinglesWomen]
	if men.YouthOnly || len(men.PlayerIDs) != 1 || !slices.Equal(men.AgeCategories, []string{"u13"}) {
		t.Errorf("a ticked singles keeps its players: %+v", men)
	}
	if !women.Auto || !women.YouthOnly || len(women.PlayerIDs) != 0 {
		t.Errorf("youth alone makes an empty youth singles: %+v", women)
	}
	if women.Format != "groups_elimination" || got[DoublesMixed].Format != "elimination" || got[TeamsMen].Format != "elimination" {
		t.Error("wrong formats", women.Format, got[DoublesMixed].Format, got[TeamsMen].Format)
	}
}
