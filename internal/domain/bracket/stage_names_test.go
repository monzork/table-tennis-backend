package bracket_test

import (
	"fmt"
	"testing"

	"table-tennis-backend/internal/domain/bracket"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

func TestStageNameForCount_NoCollisions(t *testing.T) {
	want := map[int]string{1: "final", 2: "semifinal", 4: "quarterfinal", 8: "r16", 16: "r32", 32: "r64", 64: "r128"}
	for pairs, name := range want {
		if got := bracket.StageNameForCountForTest(pairs, 0); got != name {
			t.Errorf("pairs=%d: got %q, want %q", pairs, got, name)
		}
	}
	if got := bracket.StageNameForCountForTest(32, 2); got != "tier2_r64" {
		t.Errorf("tier prefix: got %q", got)
	}
}

// Every round of every bracket size gets its own stage name, including draws
// above 32 that used to reuse "r32" for several rounds.
func TestBuildBracketRounds_UniqueStageNamesAcrossSizes(t *testing.T) {
	for _, n := range []int{1, 2, 3, 5, 6, 9, 17, 33, 65} {
		players := make([]*player.Player, n)
		for i := range players {
			players[i] = &player.Player{ID: fmt.Sprintf("p%d", i+1), SinglesElo: int16(2000 - i)}
		}
		ev := &event.Event{ID: "t", Type: "singles", Format: "elimination"}
		rounds := bracket.BuildBracketRoundsForTest(ev, "", players, 0)
		seen := map[string]bool{}
		for _, r := range rounds {
			if len(r.Matches) == 0 {
				continue
			}
			stage := r.Matches[0].Stage
			if seen[stage] {
				t.Errorf("n=%d: stage %q used by two rounds", n, stage)
			}
			seen[stage] = true
		}
		if n >= 2 && !seen["final"] {
			t.Errorf("n=%d: no final round (%v)", n, seen)
		}
	}
}
