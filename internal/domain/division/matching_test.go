package division

import "testing"

func TestFirstForEvent(t *testing.T) {
	top := int16(1300)
	divs := []*Division{
		{Name: "none", Category: "both"},
		{Name: "doubles", Category: "doubles", MinElo: 1},
		{Name: "low", Category: "both", MinElo: 1, MaxElo: &top},
	}
	if d := FirstForEvent(divs, "singles", 1300); d == nil || d.Name != "low" {
		t.Errorf("the upper bound counts, got %+v", d)
	}
	if d := FirstForEvent(divs, "singles", 1301); d != nil {
		t.Errorf("expected none, got %s", d.Name)
	}
}
