package event

import "testing"

func TestMatch_IsKnockout(t *testing.T) {
	parent := "x"
	for _, m := range []Match{{Stage: ""}, {Stage: "group"}, {Stage: "custom"}, {Stage: "final", TeamMatchID: &parent}} {
		if m.IsKnockout() {
			t.Errorf("%q is not a bracket match", m.Stage)
		}
	}
	if !(Match{Stage: "semifinal"}).IsKnockout() {
		t.Error("a semifinal is a bracket match")
	}
}
