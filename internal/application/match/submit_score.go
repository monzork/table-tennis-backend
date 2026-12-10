package match

import (
	"context"

	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/event"
)

var (
	// ErrMatchNotFound means the submitted id names no match.
	ErrMatchNotFound = errs.NotFound("match not found")
	// ErrTableTaken means another match is being played on the requested table.
	ErrTableTaken = errs.Invalid("table is occupied")
)

// Steps of a use case that a caller words differently when they fail.
const (
	StepCreate = "create"
	StepMatch  = "match"
	StepEvent  = "event"
	StepSquads = "squads"
)

// StepError says which step of a use case failed; the message is the cause's.
type StepError struct {
	Step string
	Err  error
}

func (e *StepError) Error() string { return e.Err.Error() }
func (e *StepError) Unwrap() error { return e.Err }

// mergeReferee is the first non-empty preferred referee, else the stored one.
func mergeReferee(stored *string, preferred ...string) *string {
	for _, id := range preferred {
		if id != "" {
			return &id
		}
	}
	if stored != nil {
		s := *stored
		return &s
	}
	return nil
}

// SubmitScoreUseCase stores the scores a score form sent, together with the
// referee and table it named, creating the match first when the form only knew
// the two sides.
type SubmitScoreUseCase struct {
	matchRepo event.MatchRepository
	createUC  *CreateMatchUseCase
	updateUC  *UpdateMatchScoreUseCase
}

func NewSubmitScoreUseCase(matchRepo event.MatchRepository, createUC *CreateMatchUseCase, updateUC *UpdateMatchScoreUseCase) *SubmitScoreUseCase {
	return &SubmitScoreUseCase{matchRepo: matchRepo, createUC: createUC, updateUC: updateUC}
}

// SubmitScoreCommand is one score form submission.
type SubmitScoreCommand struct {
	MatchID     string
	EventID     string
	Stage       string
	P1ID, P2ID  string
	Scores      []string // "A-B" per set
	RefereeID   string   // empty: leave the referee as it is
	TableNumber *int     // nil: not submitted
	Forfeit     bool
	IsAdmin     bool // public form only: an admin may still change a finished match
}

// SubmitScoreResult describes what a submission did.
type SubmitScoreResult struct {
	MatchID string
	EventID string
	Stage   string
	// Before is the match as stored when the form arrived, with the submitted
	// table applied (public form only).
	Before *event.Match
	// After is the match once saved; nil when nothing was saved or it could not be reloaded.
	After *event.Match
	// PrevStatus is the match's status before the save.
	PrevStatus event.Status
	// Unchanged is set when the submission repeated what is already stored.
	Unchanged bool
}

// SubmitPublic handles the form players reach by QR code. Event and stage come
// from the stored match, never from the form, and a finished match is closed to
// everyone but an admin.
func (uc *SubmitScoreUseCase) SubmitPublic(ctx context.Context, cmd SubmitScoreCommand) (*SubmitScoreResult, error) {
	matchID := cmd.MatchID
	if !IsValidMatchID(matchID) && cmd.P1ID != "" && cmd.P2ID != "" {
		id, err := uc.createUC.FindOrCreate(ctx, cmd.EventID, cmd.P1ID, cmd.P2ID, cmd.Stage)
		if err != nil {
			return nil, &StepError{StepCreate, err}
		}
		matchID = id
	}
	if !IsValidMatchID(matchID) {
		return nil, ErrMatchNotFound
	}
	m, err := uc.matchRepo.GetState(ctx, matchID)
	if err != nil {
		return nil, ErrMatchNotFound
	}
	if m.Status == event.StatusFinished && !cmd.IsAdmin {
		return nil, ErrMatchClosed
	}

	// The public singles form has no table field, so an empty one means "not
	// submitted": keep the stored table rather than un-assigning the match.
	storedTable := m.TableNumber
	if cmd.TableNumber != nil {
		if uc.updateUC.TableTaken(ctx, m.EventID, matchID, *cmd.TableNumber) {
			return nil, ErrTableTaken
		}
		m.TableNumber = cmd.TableNumber
	}
	referee := mergeReferee(m.RefereeID, cmd.RefereeID)
	metadataChanged := !samePtr(referee, m.RefereeID) || !samePtr(m.TableNumber, storedTable)
	if metadataChanged {
		if err := uc.matchRepo.UpdateMetadata(ctx, matchID, referee, m.TableNumber); err != nil {
			return nil, err
		}
	}

	// A retried or double-tapped submit of what is already stored changes
	// nothing: skip the save (and its Elo and group work).
	unchanged := !metadataChanged && !cmd.Forfeit && m.Status == event.StatusInProgress && uc.storedSetsMatch(ctx, matchID, cmd.Scores)
	res := &SubmitScoreResult{MatchID: matchID, EventID: m.EventID, Stage: m.Stage, Before: m, PrevStatus: m.Status, Unchanged: unchanged}
	if unchanged {
		return res, nil
	}
	if err := uc.updateUC.Execute(ctx, matchID, cmd.Scores, m.EventID, m.Stage, cmd.Forfeit); err != nil {
		return nil, err
	}
	res.After, _ = uc.matchRepo.GetState(ctx, m.ID)
	return res, nil
}

// SubmitAdmin handles the admin form: event and stage are as submitted.
func (uc *SubmitScoreUseCase) SubmitAdmin(ctx context.Context, cmd SubmitScoreCommand) (*SubmitScoreResult, error) {
	matchID := cmd.MatchID
	if matchID == "" && cmd.P1ID != "" && cmd.P2ID != "" {
		id, err := uc.createUC.FindOrCreate(ctx, cmd.EventID, cmd.P1ID, cmd.P2ID, cmd.Stage)
		if err != nil {
			return nil, &StepError{StepCreate, err}
		}
		matchID = id
	}
	stage := cmd.Stage
	if stage == "" {
		stage = "group"
	}

	if IsValidMatchID(matchID) {
		if cmd.TableNumber != nil && uc.updateUC.TableTaken(ctx, cmd.EventID, matchID, *cmd.TableNumber) {
			return nil, ErrTableTaken
		}
		if err := uc.matchRepo.UpdateMetadata(ctx, matchID, mergeReferee(nil, cmd.RefereeID), cmd.TableNumber); err != nil {
			return nil, err
		}
	}

	res := &SubmitScoreResult{MatchID: matchID, EventID: cmd.EventID, Stage: stage}
	if prev, err := uc.matchRepo.GetState(ctx, matchID); err == nil {
		res.PrevStatus = prev.Status
	}
	if err := uc.updateUC.Execute(ctx, matchID, cmd.Scores, cmd.EventID, stage, cmd.Forfeit); err != nil {
		return nil, err
	}
	res.After, _ = uc.matchRepo.GetState(ctx, matchID)
	return res, nil
}

// storedSetsMatch reports whether raw, the submitted set scores, is exactly
// what the match already stores.
func (uc *SubmitScoreUseCase) storedSetsMatch(ctx context.Context, matchID string, raw []string) bool {
	want, err := ParseSetScores(raw)
	if err != nil || len(want) == 0 {
		return false
	}
	have, err := uc.matchRepo.GetSets(ctx, matchID)
	if err != nil || len(have) != len(want) {
		return false
	}
	for i := range want {
		if have[i].Number != want[i].Number || have[i].ScoreA != want[i].ScoreA || have[i].ScoreB != want[i].ScoreB {
			return false
		}
	}
	return true
}

// samePtr reports whether two optional values are both unset or equal.
func samePtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
