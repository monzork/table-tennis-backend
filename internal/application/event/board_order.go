package event

import (
	"slices"

	eventdomain "table-tennis-backend/internal/domain/event"
)

// SortByTable orders cards by table number, so a board's matches in progress
// read in the same order as the tables in the hall.
func SortByTable(cards []BoardCard) {
	slices.SortStableFunc(cards, func(a, b BoardCard) int {
		return eventdomain.CompareTables(a.TableNumber, b.TableNumber)
	})
}
