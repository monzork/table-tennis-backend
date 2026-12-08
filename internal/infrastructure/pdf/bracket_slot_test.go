package pdf

import "testing"

func TestBracketSlotText(t *testing.T) {
	if got := bracketSlotText(nil, "es", nil); got != "BYE" {
		t.Errorf("bye: got %q", got)
	}
	if got := bracketSlotText(&pdfMatchSlot{}, "es", nil); got != "Por definir" {
		t.Errorf("undecided: got %q", got)
	}
}
