package event

import (
	"context"
	"log/slog"

	"table-tennis-backend/internal/domain/bracket"
	"table-tennis-backend/internal/domain/event"
)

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
	if t.Status == event.StatusFinished {
		return nil
	}

	knockout := make(map[string][]event.Match) // by division
	groupsOnly := *t
	groupsOnly.Matches = nil
	for _, m := range t.Matches {
		if m.IsKnockout() {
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

	for _, div := range bracket.BuildBracket(&groupsOnly, divisions, nil).Divisions {
		matches := knockout[div.ID]
		if len(matches) == 0 || !div.AllGroupsFinished {
			continue
		}

		if !bracket.IsStale(div, matches, t.Teams) {
			continue
		}
		started := false
		var ids []string
		for _, m := range matches {
			ids = append(ids, m.ID)
			started = started || m.Status != event.StatusScheduled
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
