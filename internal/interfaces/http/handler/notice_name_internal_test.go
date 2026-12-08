package handler

import (
	"testing"

	"table-tennis-backend/internal/domain/player"
)

func TestNoticeName(t *testing.T) {
	ana, bea := &player.Player{FirstName: "Ana", LastName: "Ruiz"}, &player.Player{FirstName: "Bea"}
	if noticeName(nil) != "TBD" || noticeName([]*player.Player{ana}) != "Ana Ruiz" || noticeName([]*player.Player{ana, bea}) != "Ana / Bea" {
		t.Error("wrong name")
	}
}
