package bracket

import (
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
)

type Bracket struct {
	Event     *event.Event
	Type      string
	Format    string
	Divisions []Division
	IsPublic  bool
	T         map[string]string
}

type Division struct {
	ID             string
	Name           string
	Color          string
	MinElo         int16
	MaxElo         *int16
	IsUnclassified bool
	Players        []*player.Player

	// UnassignedPlayers are division participants not present in any of this
	// division's Groups — e.g. someone enrolled after group seeding was
	// already generated/locked. Only populated for groups_elimination /
	// single_division_multiple_brackets formats, where group membership is
	// meaningful.
	UnassignedPlayers []*player.Player

	// GroupID is the DB group ID for elimination-format seeding draw.
	// Empty for rounds-robin / groups-elimination divisions.
	GroupID string

	Format             string
	Standings          []PlayerStanding
	RoundRobinMatches  []Match
	RoundRobinFinished bool

	Groups            []Group
	AllGroupsFinished bool

	KnockoutBrackets []KnockoutBracket
}

type KnockoutBracket struct {
	Tier         int
	Name         string
	Advancing    []*player.Player
	GroupID      string
	Rounds       []Round
	RoundsLeft   []Round
	RoundsRight  []Round
	RoundsCenter []Round
	// Placements maps player ID to a short placement label ("Champion",
	// "Finalist", "3rd Place", "Quarter-Finals", ...) -- see
	// PlayerPlacements. Empty for a player with no finished match yet.
	Placements map[string]string
	// Started is true once this tier's first round has at least one real,
	// persisted Match (i.e. StartKnockoutStageUseCase has actually run for
	// it) rather than only the live-computed seeding preview. Formats with
	// no separate "Start Bracket" step (elimination, double_elimination) are
	// always Started — there's nothing to gate.
	Started bool
}

// roundHasRealMatch reports whether any match slot in the round already has
// a persisted event.Match backing it (as opposed to being purely a
// projected pairing computed from seeding/standings).
func roundHasRealMatch(round Round) bool {
	for _, m := range round.Matches {
		if m.Match != nil {
			return true
		}
	}
	return false
}

type PlayerStanding = event.PlayerStanding

type Group struct {
	ID        string
	Name      string
	Players   []*player.Player
	Standings []PlayerStanding
	Matches   []Match
	Finished  bool
}

type Match struct {
	Player1 *player.Player
	Player2 *player.Player
	Match   *event.Match
	Stage   string
	BestOf  int
}

type Round struct {
	Name    string
	Matches []BracketMatch
}

type BracketMatch struct {
	Player1 *MatchSlot
	Player2 *MatchSlot
	Match   *event.Match
	Stage   string
	BestOf  int
}

type MatchSlot struct {
	Seed   int
	Player *player.Player
	// BracketPos is the slot's 0-based leaf position in the canonical
	// seeding arrangement (getSeedingArrangement) at the bracket's initial
	// size. Positions are laid out so that any two sibling slots at any
	// round always land in a contiguous half of the array -- pairing (or
	// sorting a round's pairs) by ascending BracketPos therefore recovers
	// the true bracket-tree adjacency, independent of the arbitrary order
	// real match rows come back from the DB in. See sortPairsByBracketPos.
	BracketPos int
}

// player1IsTeamA reports whether Player1 corresponds to the underlying match's
// TeamA side. Player1/Player2 are assigned by bracket seed position, which does
// not necessarily match TeamA/TeamB in the stored match record, so score and
// winner display must resolve through this rather than assuming Player1==TeamA.
func (bm BracketMatch) player1IsTeamA() bool {
	if bm.Match == nil || bm.Player1 == nil || bm.Player1.Player == nil || len(bm.Match.TeamA) == 0 {
		return true
	}
	return bm.Match.TeamA[0].ID == bm.Player1.Player.ID
}

// Player1Score and Player2Score return the correct score for each displayed
// slot, regardless of which side (TeamA/TeamB) that slot actually is.
func (bm BracketMatch) Player1Score() int {
	if bm.Match == nil {
		return 0
	}
	if bm.player1IsTeamA() {
		return bm.Match.ScoreA()
	}
	return bm.Match.ScoreB()
}

func (bm BracketMatch) Player2Score() int {
	if bm.Match == nil {
		return 0
	}
	if bm.player1IsTeamA() {
		return bm.Match.ScoreB()
	}
	return bm.Match.ScoreA()
}

// Player1Won and Player2Won report whether the displayed slot is the winner.
func (bm BracketMatch) Player1Won() bool {
	if bm.Match == nil {
		return false
	}
	if bm.player1IsTeamA() {
		return bm.Match.WinnerTeam == "A"
	}
	return bm.Match.WinnerTeam == "B"
}

func (bm BracketMatch) Player2Won() bool {
	if bm.Match == nil {
		return false
	}
	if bm.player1IsTeamA() {
		return bm.Match.WinnerTeam == "B"
	}
	return bm.Match.WinnerTeam == "A"
}
