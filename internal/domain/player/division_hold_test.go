package player

import "testing"

func TestDivisionHold(t *testing.T) {
	bandMin := func(elo int16) int16 {
		if elo >= 1300 {
			return 1300
		}
		return 0
	}
	p := &Player{SinglesElo: 1310}
	play := func(newElo int16) {
		before := p.SinglesElo
		p.SinglesElo = newElo
		p.DivisionFloor, p.DivisionProtection = p.NextDivisionHold(before, bandMin, 2, 40)
		p.DivisionBuffer = 40
	}

	p.SinglesElo = 1290
	play(1310) // promoted
	if p.DivisionFloor != 1300 || p.DivisionProtection != 2 {
		t.Fatalf("promotion: floor %d protection %d", p.DivisionFloor, p.DivisionProtection)
	}
	play(1220) // first protected tournament
	if p.DivisionElo() != 1300 || p.SinglesElo != 1220 {
		t.Fatalf("protected: division Elo %d, rating %d", p.DivisionElo(), p.SinglesElo)
	}
	play(1270) // second: protection ends, inside the buffer
	if p.DivisionProtection != 0 || p.DivisionElo() != 1300 {
		t.Fatalf("buffer: protection %d division Elo %d", p.DivisionProtection, p.DivisionElo())
	}
	play(1259) // below the buffer
	if p.DivisionFloor != 0 || p.DivisionElo() != 1259 {
		t.Fatalf("relegation: floor %d division Elo %d", p.DivisionFloor, p.DivisionElo())
	}

	if got := p.DivisionEloFor("open", "doubles"); got != p.DoublesElo {
		t.Errorf("doubles must ignore holds, got %d", got)
	}
	if got := p.DivisionEloFor("open", "singles"); got != 1259 {
		t.Errorf("open singles: got %d", got)
	}
}

func TestEntryHold(t *testing.T) {
	p := &Player{SinglesElo: 1200, DivisionFloor: 1300, DivisionProtection: 1}
	if p.EntryDivisionFloor("open") != 1300 || p.EntryDivisionFloor("u13") != 0 {
		t.Error("only open entries carry the hold")
	}
	p.ApplyEntryHold(0)
	if p.DivisionElo() != 1200 {
		t.Errorf("an entry made without a hold uses the rating, got %d", p.DivisionElo())
	}
	p.ApplyEntryHold(1300)
	if p.DivisionElo() != 1300 {
		t.Errorf("an entry keeps its hold, got %d", p.DivisionElo())
	}
}
