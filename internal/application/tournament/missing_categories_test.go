package tournament_test

import (
	"slices"
	"testing"

	"table-tennis-backend/internal/application/tournament"
	eventDomain "table-tennis-backend/internal/domain/event"
	tournamentDomain "table-tennis-backend/internal/domain/tournament"
)

func TestMissingCategories(t *testing.T) {
	keys := func(events ...*eventDomain.Event) []string {
		var out []string
		for _, c := range tournament.MissingCategories(&tournamentDomain.Tournament{Events: events}) {
			out = append(out, c.Key)
		}
		return out
	}
	// A mixed doubles stored the old way still counts as present.
	if got := keys(&eventDomain.Event{Type: "doubles", EventCategory: "open"}); slices.Contains(got, "doublesMixed") {
		t.Error("old mixed doubles offered again")
	}
	// A youth event does not stand in for the adult one.
	if got := keys(&eventDomain.Event{Type: "singles", EventCategory: "men", AgeCategory: "u13"}); !slices.Contains(got, "singlesMen") {
		t.Error("adult men's singles should still be missing", got)
	}
}
