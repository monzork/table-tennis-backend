package tournament

import (
	"testing"

	playerDomain "table-tennis-backend/internal/domain/player"
)

func TestCustomEventConfig_AcceptsByElo(t *testing.T) {
	man := &playerDomain.Player{Gender: "M", SinglesElo: 1800}
	top := CustomEventConfig{MinElo: 1800, Gender: "M"}
	mid := CustomEventConfig{MinElo: 1150, MaxElo: 1799}

	if !top.accepts(man) || mid.accepts(man) {
		t.Error("1800 belongs to 1800+ and not to 1150-1799")
	}
	if top.accepts(&playerDomain.Player{Gender: "F", SinglesElo: 1900}) {
		t.Error("a men's range must not take a woman")
	}
	if !(CustomEventConfig{}).accepts(man) {
		t.Error("without a range the hand-picked player is taken as is")
	}
}
