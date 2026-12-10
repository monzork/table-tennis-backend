package tournament_test

import (
	"slices"
	"testing"

	"opentdmni/internal/domain/event"
	"opentdmni/internal/domain/tournament"
)

func TestAgeCategories(t *testing.T) {
	first, last := event.OrderedAgeCategories[0], event.OrderedAgeCategories[len(event.OrderedAgeCategories)-1]
	tt := &tournament.Tournament{Events: []*event.Event{{AgeCategory: last}, {AgeCategory: first}, {AgeCategory: first}}}
	if got := tt.AgeCategories(); !slices.Equal(got, []string{first, last}) {
		t.Error(got)
	}
}
