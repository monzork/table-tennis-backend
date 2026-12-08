package handler

import "table-tennis-backend/internal/domain/player"

// sideName is how a notification names one side of a match.
func noticeName(side []*player.Player) string {
	switch {
	case len(side) == 0:
		return "TBD"
	case len(side) > 1:
		return side[0].FirstName + " / " + side[1].FirstName
	}
	return side[0].FirstName + " " + side[0].LastName
}
