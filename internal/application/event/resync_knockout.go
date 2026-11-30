package event

import (
	"context"
	"log/slog"
	"strings"

	"table-tennis-backend/internal/domain/bracket"
	"table-tennis-backend/internal/domain/event"
)

// isKnockoutMatch reports whether m is a top-level bracket match.
func isKnockoutMatch(m event.Match) bool {
	return m.TeamMatchID == nil && m.Stage != "" && m.Stage != "group" && !strings.HasPrefix(m.Stage, "custom")
}

// Resync redraws already-generated knockouts after a group result changed. A
// division whose knockout no longer matches the standings gets its matches
// replaced, but only while none of them has been started: played knockout
// results are never thrown away.
//
// ponytail: a hand-ordered "Knockout Seeds" draw is left as the admin saved it.
func (uc *StartKnockoutStageUseCase) Resync(ctx context.Context, eventID string) error {
	t, err := uc.repo.GetByID(ctx, eventID)
	if err != nil {
		return err
	}
	if t.Status == "finished" {
		return nil
	}

	knockout := make(map[string][]event.Match) // by division
	groupsOnly := *t
	groupsOnly.Matches = nil
	for _, m := range t.Matches {
		if isKnockoutMatch(m) {
			knockout[m.DivisionID] = append(knockout[m.DivisionID], m)
		} else {
			groupsOnly.Matches = append(groupsOnly.Matches, m)
		}
	}
	if len(knockout) == 0 {
		return nil
	}

	divisions, err := uc.divisionRepo.GetAll(ctx)
	if err != nil {
		return err
	}

	// A stored doubles/team side may carry a member's ID or the team's.
	teamOf := make(map[string]string)
	for _, team := range t.Teams {
		for _, p := range team.Players {
			teamOf[p.ID] = team.ID
		}
	}
	pair := func(a, b string) string {
		if id := teamOf[a]; id != "" {
			a = id
		}
		if id := teamOf[b]; id != "" {
			b = id
		}
		return min(a, b) + "|" + max(a, b)
	}

	for _, div := range bracket.BuildBracket(&groupsOnly, divisions, nil).Divisions {
		matches := knockout[div.ID]
		if len(matches) == 0 || !div.AllGroupsFinished {
			continue
		}

		drawn := make(map[string]bool)
		for _, kb := range div.KnockoutBrackets {
			if len(kb.Rounds) == 0 {
				continue
			}
			for _, mv := range kb.Rounds[0].Matches {
				if mv.Player1 != nil && mv.Player2 != nil && mv.Player1.Player != nil && mv.Player2.Player != nil {
					drawn[pair(mv.Player1.Player.ID, mv.Player2.Player.ID)] = true
				}
			}
		}

		stale, started := false, false
		var ids []string
		for _, m := range matches {
			ids = append(ids, m.ID)
			started = started || m.Status != "scheduled"
			if len(m.TeamA) == 0 || len(m.TeamB) == 0 || !drawn[pair(m.TeamA[0].ID, m.TeamB[0].ID)] {
				stale = true
			}
		}
		if !stale {
			continue
		}
		if started {
			slog.Warn("group result changed but the knockout has already started; left as is", "eventID", eventID, "divisionID", div.ID)
			continue
		}

		if err := uc.matchRepo.DeleteMatches(ctx, ids); err != nil {
			return err
		}
		if err := uc.Execute(ctx, eventID, div.ID); err != nil {
			return err
		}
	}
	return nil
}
