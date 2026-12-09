package event

// FinishMatchCommand carries all data needed to finish a match including bracket advancement.
type FinishMatchCommand struct {
	MatchID    string
	WinnerTeam string
}

// StartMatchCommand carries all inputs needed to atomically start a match.
type StartMatchCommand struct {
	MatchID     string
	EventID     string
	TableNumber *int // nil = auto-assign
}

// StartMatchResult holds outcome of starting a match.
type StartMatchResult struct {
	TableNumber int
	Pin         string
	PlayerAName string
	PlayerBName string
}

// CreateSubMatchesCommand carries all data needed to create sub-matches for a team match.
type CreateSubMatchesCommand struct {
	ParentMatchID string
	EventID       string
	Stage         string
	TeamFormat    string   // "olympic", "swaythling", or "corbillon"
	TeamAPlayers  []string // player IDs
	TeamBPlayers  []string
}

// SubMatchSquadAssignment describes player assignments for a single sub-match.
type SubMatchSquadAssignment struct {
	SubMatchID     string
	TeamAPlayer1ID string
	TeamAPlayer2ID string // empty = no second player
	TeamBPlayer1ID string
	TeamBPlayer2ID string
}

// UpdateSubMatchSquadsCommand carries all player assignments for the sub-matches of a team match.
type UpdateSubMatchSquadsCommand struct {
	ParentMatchID string
	Assignments   []SubMatchSquadAssignment
}
