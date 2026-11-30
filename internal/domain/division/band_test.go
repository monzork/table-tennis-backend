package division

import "testing"

func TestBandMin(t *testing.T) {
	top := int16(2000)
	divs := []*Division{{Gender: "both", MinElo: 1}, {Gender: "M", MinElo: 1300, MaxElo: &top}}
	if got := BandMin(divs, "M", 1500); got != 1300 {
		t.Errorf("got %d", got)
	}
	if got := BandMin(divs, "F", 1500); got != 0 {
		t.Errorf("no women's division matches, got %d", got)
	}
}
