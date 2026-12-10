package event

import (
	"context"

	"table-tennis-backend/internal/domain/errs"
)

// ErrNextMatchStarted is returned when recording a result would change who
// plays a later match that has already started, which would rewrite a game in
// progress. Reset the later match first.
var ErrNextMatchStarted = errs.Invalid("the next match has already started; reset it before changing this result")

// What happens when a match is scored: who has won, who moves on in the
// bracket, and what that does to the team tie the match belongs to. Storage is
// reached through ResultStore, whose calls share one transaction.

// Outcome is where a score leaves a match. Winner is "A" or "B" once decided.
type Outcome struct {
	Status Status
	Winner string
}

// Outcome of a match played to these sets under the stage's rule.
func (r StageRule) Outcome(sets []MatchSet) Outcome {
	needed, winsA, winsB := r.SetWins(sets)
	switch {
	case winsB >= needed:
		return Outcome{Status: StatusFinished, Winner: "B"}
	case winsA >= needed:
		return Outcome{Status: StatusFinished, Winner: "A"}
	}
	return Outcome{Status: StatusInProgress}
}

// MatchLinks is how a match connects to others.
type MatchLinks struct {
	ID           string
	SideA, SideB string // who plays each side (first player of a doubles pair)
	// PartnerA, PartnerB are the second players of a doubles pair, "" otherwise.
	PartnerA, PartnerB string
	TeamMatchID        string // the team tie this rubber belongs to, if any
	NextMatchID        string // where the winner goes next, if anywhere
	NextSlot           string // the side they take there: "A" or "B"
}

// Rubber is one match of a team tie.
type Rubber struct {
	ID string
	Outcome
}

// ResultStore is what recording a result needs from storage.
type ResultStore interface {
	// SaveOutcome stores a match's status and its winner, clearing any
	// previous winner when the outcome has none.
	SaveOutcome(ctx context.Context, matchID string, outcome Outcome) error
	// SeatWinner puts a player (and a doubles partner, "" for singles) into a
	// side of a match. It fails with ErrNextMatchStarted when that match has
	// started and the seat would change hands.
	SeatWinner(ctx context.Context, matchID, slot, playerID, partnerID string) error
	// ReleaseSeat is called when a match stops being decided. The seat cannot
	// be emptied (a match always names both sides), so it is left for the next
	// winner to overwrite, but if the later match has started with one of
	// these players in the seat it fails with ErrNextMatchStarted.
	ReleaseSeat(ctx context.Context, matchID, slot string, players ...string) error
	Rubbers(ctx context.Context, teamMatchID string) ([]Rubber, error)
	// TeamMatch returns nil when the tie no longer exists.
	TeamMatch(ctx context.Context, matchID string) (*MatchLinks, error)
	// StandDownRubbers puts the other rubbers still in progress back to scheduled.
	StandDownRubbers(ctx context.Context, teamMatchID, exceptID string) error
}

// RecordResult applies an outcome to a match and everything that follows.
func RecordResult(ctx context.Context, store ResultStore, match MatchLinks, outcome Outcome) error {
	if err := store.SaveOutcome(ctx, match.ID, outcome); err != nil {
		return err
	}
	if err := advance(ctx, store, match, outcome); err != nil {
		return err
	}
	if match.TeamMatchID == "" {
		return nil
	}

	rubbers, err := store.Rubbers(ctx, match.TeamMatchID)
	if err != nil {
		return err
	}
	for i := range rubbers {
		if rubbers[i].ID == match.ID {
			rubbers[i].Outcome = outcome
		}
	}
	tie, err := store.TeamMatch(ctx, match.TeamMatchID)
	if err != nil || tie == nil {
		return err
	}
	tieOutcome := TieOutcome(rubbers)
	if err := store.SaveOutcome(ctx, tie.ID, tieOutcome); err != nil {
		return err
	}
	if tieOutcome.Status != StatusFinished {
		return advance(ctx, store, *tie, tieOutcome)
	}
	// The tie is decided: unplayed rubbers must not look like they are running.
	if err := store.StandDownRubbers(ctx, tie.ID, match.ID); err != nil {
		return err
	}
	return advance(ctx, store, *tie, tieOutcome)
}

// TieOutcome is where a team tie stands given its rubbers. A side that wins
// enough rubbers takes the tie. A rubber that was double-forfeited is dead: it
// counts for neither side, so once every rubber is settled the side with more
// wins takes the tie rather than leaving it undecidable. An even split stays
// in progress for an admin to declare a winner.
func TieOutcome(rubbers []Rubber) Outcome {
	winsA, winsB := RubberWins(rubbers)
	if winner := TeamMatchWinner(winsA, winsB); winner != "" {
		return Outcome{Status: StatusFinished, Winner: winner}
	}
	for _, r := range rubbers {
		if r.Status != StatusFinished && r.Status != StatusDoubleForfeit {
			return Outcome{Status: StatusInProgress}
		}
	}
	switch {
	case winsA > winsB:
		return Outcome{Status: StatusFinished, Winner: "A"}
	case winsB > winsA:
		return Outcome{Status: StatusFinished, Winner: "B"}
	}
	return Outcome{Status: StatusInProgress}
}

// advance moves a decided match's winner into their next match, and takes
// them back out when the match stops being decided.
func advance(ctx context.Context, store ResultStore, match MatchLinks, outcome Outcome) error {
	if match.NextMatchID == "" {
		return nil
	}
	if outcome.Status != StatusFinished || (outcome.Winner != "A" && outcome.Winner != "B") {
		return store.ReleaseSeat(ctx, match.NextMatchID, match.NextSlot, match.SideA, match.SideB)
	}
	winner, partner := match.SideA, match.PartnerA
	if outcome.Winner == "B" {
		winner, partner = match.SideB, match.PartnerB
	}
	return store.SeatWinner(ctx, match.NextMatchID, match.NextSlot, winner, partner)
}

// RubberWins counts the finished rubbers each side of a tie has won.
func RubberWins(rubbers []Rubber) (winsA, winsB int) {
	for _, r := range rubbers {
		if r.Status != StatusFinished {
			continue
		}
		switch r.Winner {
		case "A":
			winsA++
		case "B":
			winsB++
		}
	}
	return winsA, winsB
}

// RubbersPerTie is how many matches a team tie is made of.
const RubbersPerTie = 5

// RubberType says whether the rubber at this position (from 1) is singles or
// doubles. The Olympic format opens with the doubles; the Corbillon format
// plays it third. An empty format means Olympic.
func RubberType(teamFormat string, order int) string {
	if teamFormat == "" {
		teamFormat = "olympic"
	}
	if (teamFormat == "olympic" && order == 1) || (teamFormat == "corbillon" && order == 3) {
		return "doubles"
	}
	return "singles"
}
