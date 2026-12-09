package event

import (
	"time"

	tournamentDomain "table-tennis-backend/internal/domain/event"
)

type BoardCard struct {
	MatchID            string
	Status             tournamentDomain.Status
	Stage              string
	BestOf             int
	PlayerAName        string
	PlayerBName        string
	P1Id               string
	P2Id               string
	TableNumber        *int
	ScoreA             int
	ScoreB             int
	Pin                string
	GroupName          string
	DivisionName       string
	P1InMatch          bool
	P2InMatch          bool
	EventID            string
	TournamentName     string
	QueuePosition      int
	RoundNumber        int
	Category           string
	EstimatedStartTime *time.Time
	UpdatedAt          *time.Time // last change to the match, to list the latest finished first
	// NextUp marks the match to call next: first in the queue with both players
	// free and rested.
	NextUp bool
	// WaitingSince is when the longest-idle of the match's free players last
	// finished a match; nil when none of them has played yet.
	WaitingSince *time.Time

	// HasProposal is true when a player has submitted a score proposal for
	// this match that's still awaiting confirmation (by the opponent or an
	// admin) -- see MatchRepository.ProposeScore / MatchHandler.AdminConfirmProposal.
	HasProposal bool

	// ProjectedEloWinA/LossA and ProjectedEloWinB/LossB preview the Elo
	// points player A/B would gain/lose from this specific match if they win
	// or lose, computed from both sides' current Elo. Nil when either side
	// isn't a resolved player yet.
	ProjectedEloWinA  *float64
	ProjectedEloLossA *float64
	ProjectedEloWinB  *float64
	ProjectedEloLossB *float64

	// EloDeltaA/EloDeltaB are the *actual* Elo points team A/B gained or
	// lost from this match, once Elo has been applied (event finished or
	// recalculated) -- unlike ProjectedEloWin/Loss above, these are a real
	// result, not a preview. While the owning event hasn't been finished/
	// recalculated yet, these fall back to a preview computed from current
	// Elo and the match's real winner -- see EloDeltaIsPreview.
	EloDeltaA         *float64
	EloDeltaB         *float64
	EloDeltaIsPreview bool

	// SubMatches lists the individual rubbers (Match 1, Match 2, ...) of a
	// team match card. Empty for non-team matches.
	SubMatches []SubMatchCard
	LiveSet    *tournamentDomain.MatchSet // points of the set being played, nil unless in progress
}

// SubMatchCard is one rubber inside a team match card.
type SubMatchCard struct {
	Number      int
	IsDoubles   bool
	Status      tournamentDomain.Status
	PlayerAName string
	PlayerBName string
	ScoreA      int
	ScoreB      int
}
