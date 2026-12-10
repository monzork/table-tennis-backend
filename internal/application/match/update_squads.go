package match

import (
	"context"

	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/event"
)

// squadEvents is what the squad update reads about an event.
type squadEvents interface {
	GetMeta(ctx context.Context, id string) (*event.Event, error)
	GetParticipantOrOfficialByPIN(ctx context.Context, eventID, pin string) (string, error)
}

// UpdateSquadsUseCase sets which players of a team tie play which rubbers.
type UpdateSquadsUseCase struct {
	matchRepo event.MatchRepository
	events    squadEvents
	teamUC    *TeamMatchOrchestratorUseCase
}

func NewUpdateSquadsUseCase(matchRepo event.MatchRepository, events squadEvents, teamUC *TeamMatchOrchestratorUseCase) *UpdateSquadsUseCase {
	return &UpdateSquadsUseCase{matchRepo: matchRepo, events: events, teamUC: teamUC}
}

// UpdateSquadsCommand carries the squad selects of the form: SquadA[0] is
// squad_a_p1 and so on.
type UpdateSquadsCommand struct {
	MatchID        string
	SquadA, SquadB [4]string
	// Public marks the QR/PIN form: the tie must not be finished (unless IsAdmin),
	// a valid PIN names the updating referee, and the referee and table the form
	// carries are stored with the tie (a nil TableNumber un-assigns it).
	Public      bool
	IsAdmin     bool
	Pin         string
	RefereeID   string
	TableNumber *int
}

// UpdateSquadsResult names the event the tie belongs to.
type UpdateSquadsResult struct {
	EventID string
	Stage   string
}

// ErrSquadIncomplete means a required player was not selected.
var ErrSquadIncomplete = errs.Invalid("all required players must be selected for each team")

// Execute stores the squads. When only the public metadata update fails, the
// result is returned with the error: the squads were saved.
func (uc *UpdateSquadsUseCase) Execute(ctx context.Context, cmd UpdateSquadsCommand) (*UpdateSquadsResult, error) {
	if cmd.Public && !IsValidMatchID(cmd.MatchID) {
		return nil, ErrMatchNotFound
	}
	parent, err := uc.matchRepo.GetState(ctx, cmd.MatchID)
	if err != nil {
		return nil, &StepError{StepMatch, err}
	}
	if cmd.Public && parent.Status == event.StatusFinished && !cmd.IsAdmin {
		return nil, ErrMatchClosed
	}

	var updaterPlayerID string
	if cmd.Public && cmd.Pin != "" {
		updaterPlayerID, _ = uc.events.GetParticipantOrOfficialByPIN(ctx, parent.EventID, cmd.Pin)
	}

	t, err := uc.events.GetMeta(ctx, parent.EventID)
	if err != nil {
		return nil, &StepError{StepEvent, err}
	}
	teamFormat := t.TeamFormat
	if teamFormat == "" {
		teamFormat = "olympic"
	}
	squadA, okA := squadFromSlots(cmd.SquadA, teamFormat)
	squadB, okB := squadFromSlots(cmd.SquadB, teamFormat)
	if !okA || !okB {
		return nil, ErrSquadIncomplete
	}
	if err := uc.teamUC.UpdateTeamSquads(ctx, cmd.MatchID, squadA, squadB, teamFormat, parent.Stage); err != nil {
		return nil, &StepError{StepSquads, err}
	}

	res := &UpdateSquadsResult{EventID: parent.EventID, Stage: parent.Stage}
	if cmd.Public {
		referee := mergeReferee(parent.RefereeID, cmd.RefereeID, updaterPlayerID)
		if err := uc.matchRepo.UpdateMetadata(ctx, parent.ID, referee, cmd.TableNumber); err != nil {
			return res, err
		}
	}
	return res, nil
}

// squadFromSlots keeps the selected players of one team. Every format needs
// players 1 and 2; olympic/swaythling also need 3. Corbillon instead takes an
// optional doubles pair in slots 3 and 4. ok is false when a required one is missing.
func squadFromSlots(slots [4]string, teamFormat string) (squad []string, ok bool) {
	if teamFormat == "corbillon" {
		squad = slots[:]
	} else {
		squad = slots[:3]
	}
	for i, p := range squad {
		required := i < 2 || teamFormat != "corbillon"
		if required && (p == "" || p == nilUUID) {
			return squad, false
		}
	}
	return squad, true
}

const nilUUID = "00000000-0000-0000-0000-000000000000"
