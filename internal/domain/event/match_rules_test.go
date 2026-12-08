package event

import "testing"

func TestHighPriority(t *testing.T) {
	for name, want := range map[string]bool{
		"Primera División": true, "Division I": true, "Div 1 Varonil": true,
		"Division II": false, "Division III": false, "Segunda División": false,
	} {
		if got := (&Event{Name: name}).HighPriority("group"); got != want {
			t.Errorf("%q: got %v, want %v", name, got, want)
		}
	}
	if !(&Event{}).HighPriority("final") {
		t.Error("a final is high priority")
	}
}

func TestMatchType(t *testing.T) {
	for typ, want := range map[string]string{"singles": "singles", "mixed_doubles": "doubles", "teams": "teams"} {
		if got := (&Event{Type: typ}).MatchType(); got != want {
			t.Errorf("%q: got %q, want %q", typ, got, want)
		}
	}
}
