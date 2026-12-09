package event

import (
	"context"
	"errors"

	"table-tennis-backend/internal/domain/player"
)

var ErrTableOccupied = errors.New("table occupied by another in-progress match")

// EventRepository is the core CRUD interface for the Event aggregate root.
type EventRepository interface {
	Save(ctx context.Context, t *Event) error
	GetByID(ctx context.Context, id string) (*Event, error)
	// GetByIDLite fetches an event without its heavy Matches relation, for
	// callers that only need the event's own fields (rules, teams, stage
	// config) and not its full match history.
	GetByIDLite(ctx context.Context, id string) (*Event, error)
	// GetMeta fetches only the event's own fields and stage rules.
	GetMeta(ctx context.Context, id string) (*Event, error)
	GetAll(ctx context.Context) ([]*Event, error)
	Update(ctx context.Context, t *Event) error
	UpdateEventIDBulk(ctx context.Context, eventIDs []string, tournamentID string) error
	UpdateGroups(ctx context.Context, t *Event) error
	Delete(ctx context.Context, id string) error
	GetTournamentNumTables(ctx context.Context, tournamentID string) (int, error)
	GetByParticipantID(ctx context.Context, playerID string) ([]*Event, error)
}

// ParticipantRepository manages player participation and Elo snapshots within an event.
type ParticipantRepository interface {
	UpdateParticipantElo(ctx context.Context, eventID string, playerID string, singlesElo, doublesElo int16) error
	UpdateParticipantsElo(ctx context.Context, eventID string, ageCategory string, players []*player.Player) error
	UpdateParticipantEloBefore(ctx context.Context, eventID string, playerID string, singlesElo, doublesElo int16) error
	AddParticipant(ctx context.Context, eventID string, playerID string, singlesElo, doublesElo int16) error
	RemoveParticipant(ctx context.Context, eventID string, playerID string) error
	GetParticipantSnapshots(ctx context.Context, eventID string) ([]ParticipantSnapshot, error)
	// GetSnapshotsByEvents is GetParticipantSnapshots for several events at once.
	GetSnapshotsByEvents(ctx context.Context, eventIDs []string) (map[string][]ParticipantSnapshot, error)
	GetParticipantOrOfficialByPIN(ctx context.Context, eventID string, pin string) (string, error)
	// GetPreviousEloSnapshots returns, for every player who has at least one
	// finished event, the Elo ("singles" or "doubles") they held immediately
	// before their most recently finished event -- the elo_before_* value on
	// that event_participants row. Used as the baseline for showing rank
	// movement on the public leaderboard.
	GetPreviousEloSnapshots(ctx context.Context, rankType string, ageCategory string) (map[string]int16, error)
	// SavePlacementResults persists each player's final tournament placement
	// and Elo bonus for this event as a durable record -- see
	// PlacementRecord and GetPlacementHistoryByPlayerID.
	SavePlacementResults(ctx context.Context, eventID string, results map[string]PlacementDetail) error
	// GetPlacementHistoryByPlayerID returns every placement bonus a player
	// has ever earned, across every event, newest tournament first.
	GetPlacementHistoryByPlayerID(ctx context.Context, playerID string) ([]PlacementRecord, error)
}

// TeamRepository manages teams and their player rosters (doubles/team-format events).
type TeamRepository interface {
	SaveTeam(ctx context.Context, team *Team) error
	DeleteTeam(ctx context.Context, id string) error
	AddPlayerToTeam(ctx context.Context, teamID string, playerID string) error
	RemovePlayerFromTeam(ctx context.Context, teamID string, playerID string) error
}

// OfficialRepository manages referees/officials assigned to a tournament. An
// official is scoped to the whole parent tournament (shared across all its
// child events/categories), not just the single event ID passed in — the
// implementation resolves that event's parent tournament internally.
type OfficialRepository interface {
	AddOfficial(ctx context.Context, eventID string, playerID string, pin string) error
	RemoveOfficial(ctx context.Context, eventID string, playerID string) error
	GetOfficials(ctx context.Context, eventID string) ([]ParticipantSnapshot, error)
	GetParticipantOrOfficialByPIN(ctx context.Context, eventID string, pin string) (string, error)
}

// Repository is the full Event aggregate repository. Prefer depending on the narrower
// EventRepository/ParticipantRepository/TeamRepository/OfficialRepository interfaces where a
// use case only needs one slice of this capability.
type Repository interface {
	EventRepository
	ParticipantRepository
	TeamRepository
	OfficialRepository
}

type MatchRepository interface {
	// SaveAll writes several matches at once.
	SaveAll(ctx context.Context, matches []*Match) error
	Save(ctx context.Context, m *Match) error
	CountUnfinishedMatches(ctx context.Context, eventID string) (int, error)
	CountFinishedMatches(ctx context.Context, eventID string) (int, error)
	// GroupStageFinished is the stored-matches form of the GroupStageFinished
	// function: group matches exist and every one (rubbers aside) is finished.
	GroupStageFinished(ctx context.Context, eventID string) (bool, error)
	GetAll(ctx context.Context) ([]*Match, error)
	GetByID(ctx context.Context, id string) (*Match, error)
	// GetState reads only the match itself, in one query: TeamA and TeamB carry
	// just player IDs, and Sets is empty. For callers that need its status,
	// table or event rather than the players.
	GetState(ctx context.Context, id string) (*Match, error)
	GetSets(ctx context.Context, matchID string) ([]MatchSet, error)
	GetSubMatches(ctx context.Context, parentMatchID string) ([]*Match, error)
	GetMatchByParticipants(ctx context.Context, eventID, p1ID, p2ID, stage string) (*Match, error)
	GetInProgressMatchOnTable(ctx context.Context, tableNumber int, eventID, tournamentID string) (*Match, error)
	// isForfeit marks the match as a walkover (one side defaulted) rather
	// than real play: winner/loser and bracket advancement work exactly as
	// normal, but neither side's Elo changes (see the IsForfeit guard in
	// RecalculateEventEloUseCase/FinishEventUseCase), and it's
	// flagged distinctly in the UI/history.
	UpdateScore(ctx context.Context, id string, sets []MatchSet, stageRule StageRule, isForfeit bool) error
	// DoubleForfeit marks a match as a no-contest: both sides defaulted, so
	// neither wins, no Elo is applied, and no one advances in the bracket.
	DoubleForfeit(ctx context.Context, id string) error
	ProposeScore(ctx context.Context, matchID string, sets []MatchSet, proposedByPlayerID string, stageRule StageRule) error
	ClearScoreProposal(ctx context.Context, matchID string) error
	GetOccupiedTablesByEvent(ctx context.Context, eventID string) ([]int, error)
	GetOccupiedTablesByTournament(ctx context.Context, tournamentID string) ([]int, error)
	IsTableOccupiedByOtherMatch(ctx context.Context, matchID string, tableNumber int) (bool, error)
	UpdateMetadata(ctx context.Context, matchID string, refereeID *string, tableNumber *int) error
	ResetMatch(ctx context.Context, matchID string) error
	HasStartedOrFinishedMatches(ctx context.Context, eventID string) (bool, error)
	DeleteByEvent(ctx context.Context, eventID string) error
	DeleteMatches(ctx context.Context, matchIDs []string) error
	FinishMatch(ctx context.Context, cmd FinishMatchCommand) error
	FindOrCreateMatch(ctx context.Context, eventID, p1ID, p2ID, stage, matchType string) (string, error)
	// Team match orchestration
	CreateSubMatches(ctx context.Context, cmd CreateSubMatchesCommand) error
	UpdateSubMatchSquads(ctx context.Context, cmd UpdateSubMatchSquadsCommand) error
	// UpdateEloDeltas persists the per-match Elo points gained/lost by each
	// team, for every match in one statement, computed once Elo is applied
	// for the event -- see EloDeltaUpdate.
	UpdateEloDeltas(ctx context.Context, updates []EloDeltaUpdate) error
}

// EloDeltaUpdate pairs a match with the per-side Elo points gained/lost by
// each team, computed once Elo is applied for the whole event -- see
// MatchRepository.UpdateEloDeltas.
type EloDeltaUpdate struct {
	MatchID string
	DeltaA  *float64
	DeltaB  *float64
}
