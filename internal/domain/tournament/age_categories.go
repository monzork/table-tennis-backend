package tournament

import (
	"slices"

	"table-tennis-backend/internal/domain/event"
)

// AgeCategories lists the age brackets that have an event, youngest first as
// event.OrderedAgeCategories orders them.
func (t *Tournament) AgeCategories() []string {
	var ages []string
	for _, age := range event.OrderedAgeCategories {
		if slices.ContainsFunc(t.Events, func(e *event.Event) bool { return e.AgeCategory == age }) {
			ages = append(ages, age)
		}
	}
	return ages
}
