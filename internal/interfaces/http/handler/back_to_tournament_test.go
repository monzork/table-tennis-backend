package handler_test

import (
	"strings"
	"testing"
)

// The back link of an event page leads to its own tournament, not the list.
func TestEventPagesLinkBackToTheirTournament(t *testing.T) {
	s := newSim(t)
	e := s.create(scenario{name: "Back link", kind: "singles", format: "elimination", players: 4})

	for page, link := range map[string]string{
		"/public/events/" + e.ID: `href="/tournaments/` + s.parent.ID + `"`,
		"/admin/events/" + e.ID:  `href="/admin/tournaments/` + s.parent.ID + `"`,
	} {
		if code, body := s.do("GET", page, nil); code != 200 || !strings.Contains(body, link) {
			t.Errorf("%s: status %d, missing %s", page, code, link)
		}
	}
}
