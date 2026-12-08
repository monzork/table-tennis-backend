package event

import (
	"regexp"
	"strings"
)

// The \b keeps "Division II" and "III" from passing as the first division.
var firstDivisionName = regexp.MustCompile(`1st division|division (1|i)\b|div 1\b|(primera|1ra) divisi(o|ó)n`)

// HighPriority reports whether a match of this stage should get a main table.
func (e *Event) HighPriority(stage string) bool {
	return stage == "semifinal" || stage == "final" || firstDivisionName.MatchString(strings.ToLower(e.Name))
}

// MatchType is the type of the matches played in this event.
func (e *Event) MatchType() string {
	switch e.Type {
	case "doubles", "mixed_doubles":
		return "doubles"
	case "teams":
		return "teams"
	}
	return "singles"
}
