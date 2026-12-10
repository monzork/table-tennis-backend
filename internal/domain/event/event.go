package event

import (
	"errors"
	"fmt"
	"time"

	"table-tennis-backend/internal/domain/errs"
	"table-tennis-backend/internal/domain/player"
)

var ErrInvalidDates = errors.New("event end date must be after start date")

type Rule struct {
	ID          string
	Name        string
	Description string
}

// StageRule defines how many sets and points are played at a given event stage.
type StageRule struct {
	ID           string
	EventID      string
	Stage        string // "group","r32","r16","quarterfinal","semifinal","final"
	BestOf       int    // e.g. 5 or 7
	PointsToWin  int    // e.g. 11
	PointsMargin int    // must win by this many (e.g. 2)
}

// DefaultStageRules returns WTT-standard rules for all 6 stages.
func DefaultStageRules(eventID string) []StageRule {
	short := []string{"group", "r32", "r16"}
	long := []string{"quarterfinal", "semifinal", "final", "3rd_place"}
	rules := make([]StageRule, 0, 6)
	for _, s := range short {
		rules = append(rules, StageRule{ID: fmt.Sprintf("%s-%s", eventID, s), EventID: eventID, Stage: s, BestOf: 5, PointsToWin: 11, PointsMargin: 2})
	}
	for _, s := range long {
		rules = append(rules, StageRule{ID: fmt.Sprintf("%s-%s", eventID, s), EventID: eventID, Stage: s, BestOf: 7, PointsToWin: 11, PointsMargin: 2})
	}
	return rules
}

type Match struct {
	ID            string
	EventID       string
	MatchType     string // 'singles' or 'doubles'
	TeamA         []*player.Player
	TeamB         []*player.Player
	Status        Status // scheduled, in_progress, finished, double_forfeit
	IsForfeit     bool   // true when Status StatusFinished was reached via the Forfeit A/B button (a walkover), not real play
	WinnerTeam    string // 'A', 'B'
	Sets          []MatchSet
	TeamMatchID   *string
	Stage         string
	DivisionID    string // Division this match belongs to (for division-specific rules)
	UpdatedAt     *time.Time
	RefereeID     *string
	TableNumber   *int
	Pin           string
	RoundNumber   int
	QueuePosition int
	GroupID       string
	NextMatchID   string
	NextMatchSlot string
	// SetRule, when set, is the stage rule the match is played under; it
	// decides which sets are complete in ScoreA/ScoreB (see AttachStageRules).
	SetRule *StageRule
	// ProposedSets/ProposedByPlayerID/ProposedAt stage a player-submitted
	// score that has not yet been finalized. It sits here until either the
	// opposing player confirms it (or submits a correction) or an admin
	// verifies it directly — see MatchRepository.ProposeScore/ClearScoreProposal.
	ProposedSets       []MatchSet
	ProposedByPlayerID *string
	ProposedAt         *time.Time
	// EloDeltaA/EloDeltaB are the Elo points gained (positive) or lost
	// (negative) by team A/B from this specific match, set once Elo is
	// applied for the event (see FinishEventUseCase/
	// RecalculateEventEloUseCase). Nil when Elo hasn't been applied yet
	// (match unfinished, event has SkipElo, or match type "teams").
	EloDeltaA *float64
	EloDeltaB *float64
}

type MatchSet struct {
	Number int
	ScoreA int
	ScoreB int
}

// setRule is the rule that decides which sets count: the stage rule attached to
// the match (see Event.AttachStageRules) or, when none is, the WTT default
// of 11 points with a margin of 2.
func (m Match) setRule() StageRule {
	if m.SetRule != nil {
		return *m.SetRule
	}
	return StageRule{PointsToWin: 11, PointsMargin: 2}
}

// setsWon counts the complete sets each side has won under the match's rule.
func (m Match) setsWon(sets []MatchSet) (a, b int) {
	_, a, b = m.setRule().SetWins(sets)
	return a, b
}

func (m Match) ScoreA() int {
	if m.MatchType == "teams" && m.TeamMatchID == nil && len(m.Sets) == 1 {
		return m.Sets[0].ScoreA
	}
	a, _ := m.setsWon(m.Sets)
	return a
}

func (m Match) ScoreB() int {
	if m.MatchType == "teams" && m.TeamMatchID == nil && len(m.Sets) == 1 {
		return m.Sets[0].ScoreB
	}
	_, b := m.setsWon(m.Sets)
	return b
}

// AttachStageRules gives every match the stage rule it is played under, so
// ScoreA/ScoreB count sets by the configured points and margin instead of the
// 11/2 default. Call it after loading an event's matches.
func (t *Event) AttachStageRules() {
	for i := range t.Matches {
		r := t.GetEffectiveStageRule(t.Matches[i].Stage)
		t.Matches[i].SetRule = &r
	}
}

// ProposedWinner determines the winner ("A" or "B") implied by ProposedSets,
// using the same set-counting rule as ScoreA/ScoreB. Returns "" if there's no
// proposal or the proposed sets don't yet decide a winner.
func (m Match) ProposedWinner() string {
	scoreA, scoreB := m.setsWon(m.ProposedSets)
	if scoreA > scoreB {
		return "A"
	}
	if scoreB > scoreA {
		return "B"
	}
	return ""
}

type Group struct {
	ID      string
	EventID string
	Name    string
	Players []*player.Player
	Matches []Match
}

type EloUpset struct {
	MatchID    string `json:"matchId"`
	Difference int    `json:"difference"`
}

type DivisionMetric struct {
	TotalMatchesPlayed          int     `json:"totalMatchesPlayed"`
	AveragePointsPerMatch       float64 `json:"averagePointsPerMatch"`
	AverageMatchDurationSeconds int     `json:"averageMatchDurationSeconds"`
}

type TournamentMetrics struct {
	SchemaVersion int `json:"schemaVersion"`

	TotalMatchesPlayed int `json:"totalMatchesPlayed"`
	TotalSetsPlayed    int `json:"totalSetsPlayed"`
	TotalPointsScored  int `json:"totalPointsScored"`

	AveragePointsPerMatch float64 `json:"averagePointsPerMatch"`
	AverageSetsPerMatch   float64 `json:"averageSetsPerMatch"`

	CleanSweeps  int `json:"cleanSweeps"`
	DecidingSets int `json:"decidingSets"`
	Walkovers    int `json:"walkovers"`

	LongestMatchID              string `json:"longestMatchId,omitempty"`
	LongestMatchDurationSeconds int    `json:"longestMatchDurationSeconds"`

	AverageMatchDurationSeconds int `json:"averageMatchDurationSeconds"`

	AverageEloAtStart float64 `json:"averageEloAtStart"`

	MostEloGainedPlayerID string    `json:"mostEloGainedPlayerId,omitempty"`
	BiggestEloUpset       *EloUpset `json:"biggestEloUpset,omitempty"`

	DivisionMetrics map[string]DivisionMetric `json:"divisionMetrics,omitempty"`
}

type Event struct {
	ID            string
	Name          string
	Type          string // "singles", "doubles", "teams"
	EventCategory string // "men", "women", "mixed", "open"
	// AgeCategory is the youth bracket this event belongs to -- "open"
	// (the default, adult/no age limit) or one of the youth brackets in
	// OrderedAgeCategories ("u11", "u13", "u15", "u17"). It selects which
	// of a participant's Elo pools (Player.EloFor) this event's matches
	// read and write, and gates who may be enrolled (see IsAgeEligible).
	AgeCategory  string
	Format       string // "elimination", "groups_elimination", "round_robin"
	Status       Status // StatusInProgress, StatusFinished
	WinnerName   string // Name of the winner (player or team)
	Participants []*player.Player
	StartDate    time.Time
	EndDate      time.Time
	Rules        []Rule
	StageRules   []StageRule
	Matches      []Match
	Groups       []Group
	// GroupCount is the admin-desired number of round-robin groups to build.
	// 0 means auto (groups of ~4, the historical default).
	GroupCount           int
	GroupPassCount       int
	LosersGroupPassCount int
	// BestExtraQualifiers is how many next-placed players (e.g. best 3rds when
	// GroupPassCount is 2) also advance from the groups to the main bracket.
	BestExtraQualifiers int
	// KnockoutFillSize, when set (e.g. 16 for a round of 16), fills the main
	// bracket up to that many players with the best next-placed ones, in place
	// of BestExtraQualifiers. 0 leaves empty spots as byes.
	KnockoutFillSize      int
	RegistrationOpen      bool
	TournamentID          *string
	SkipElo               bool
	Teams                 []*Team
	TeamFormat            string // "olympic", "swaythling", "corbillon", or ""
	NumTables             int
	HasThirdPlaceMatch    bool
	Metrics               *TournamentMetrics
	ManualSeedingLocked   bool
	KnockoutBracketsCount int
	// SkipDivisionSplit marks events whose roster was hand-picked across Elo
	// bands (e.g. an "Open" tournament category) so the bracket view must not
	// re-bucket participants into per-division sub-brackets by their live Elo.
	SkipDivisionSplit bool
	// UseGenderDivisions marks events whose bracket should use gender-specific
	// division Elo bands (e.g. div-first-male/div-first-female) instead of the
	// shared gender-agnostic bands (div-first/div-second/...). Defaults false
	// so every event created before this field existed keeps its exact
	// existing bracket grouping.
	UseGenderDivisions bool
	// ParticipantSnapshots carries each participant's Elo before/after this
	// event. It is only populated by callers that need it (e.g. PDF export);
	// nil elsewhere.
	ParticipantSnapshots []ParticipantSnapshot
}

func NewEvent(id string, name string, tournamentType string, format string, category string, ageCategory string, start, end time.Time, rules []Rule, groupPassCount int, participants []*player.Player, hasThirdPlaceMatch bool) (*Event, error) {
	if end.Before(start) {
		return nil, ErrInvalidDates
	}
	if tournamentType == "" {
		tournamentType = "singles"
	}
	if format == "" {
		format = "elimination"
	}
	if category == "" {
		category = "open"
	}
	if ageCategory == "" {
		ageCategory = "open"
	}

	// Validation mapping mapping depending on event category
	for _, p := range participants {
		if !GenderAllowed(category, p.Gender) {
			return nil, errs.Invalid("restricted: womens category cannot contain male players")
		}
	}

	// Age-eligibility validation: play-up is allowed (see IsAgeEligible), so
	// this only rejects participants too old for the selected bracket.
	for _, p := range participants {
		if !IsAgeEligible(p, ageCategory, start.Year()) {
			return nil, errs.Invalid("restricted: %s %s does not meet the %s age requirement", p.FirstName, p.LastName, ageCategory)
		}
	}

	t := &Event{
		ID:                    id,
		Name:                  name,
		Type:                  tournamentType,
		EventCategory:         category,
		AgeCategory:           ageCategory,
		Format:                format,
		Participants:          participants,
		StartDate:             start,
		EndDate:               end,
		Rules:                 rules,
		Matches:               []Match{},
		Groups:                []Group{},
		GroupPassCount:        groupPassCount,
		RegistrationOpen:      false,
		TournamentID:          nil,
		SkipElo:               false,
		Teams:                 []*Team{},
		NumTables:             0,
		HasThirdPlaceMatch:    hasThirdPlaceMatch,
		KnockoutBracketsCount: 1,
	}
	t.StageRules = DefaultStageRules(t.ID)

	if format == "groups_elimination" || format == "round_robin" {
		if err := (&OpenBracketSnakeSeeder{}).AssignGroups(t); err != nil {
			return nil, err
		}
	}

	return t, nil
}

// GetEffectiveStageRule returns the stage rule to use for a match.
// Priority: Event Stage Rules > Default WTT Rules
func (t *Event) GetEffectiveStageRule(stage string) StageRule {
	for _, sr := range t.StageRules {
		if sr.Stage == stage {
			return sr
		}
	}

	// 3. Fallback to default WTT rules
	return StageRule{
		Stage:        stage,
		BestOf:       5,
		PointsToWin:  11,
		PointsMargin: 2,
	}
}

func (t *Event) AddMatch(match Match) {
	t.Matches = append(t.Matches, match)
}

func (t *Event) FindMatch(matchID string) (*Match, error) {
	for i := range t.Matches {
		if t.Matches[i].ID == matchID {
			return &t.Matches[i], nil
		}
	}
	return nil, errs.NotFound("match not found")
}

// Remove a match
func (t *Event) RemoveMatch(matchID string) error {
	for i, m := range t.Matches {
		if m.ID == matchID {
			t.Matches = append(t.Matches[:i], t.Matches[i+1:]...)
			return nil
		}
	}
	return errs.NotFound("match not found")
}

// UnassignPlayer takes a player/team out of whichever group holds them,
// leaving every other group untouched; they fall back to the unassigned tray.
func (t *Event) UnassignPlayer(playerID string) error {
	for i := range t.Groups {
		g := &t.Groups[i]
		for j, p := range g.Players {
			if p.ID == playerID {
				g.Players = append(g.Players[:j:j], g.Players[j+1:]...)
				return nil
			}
		}
	}
	return errors.New("player is not in any group")
}

func (t *Event) MovePlayer(playerID string, targetGroupID string, targetIndex int) error {
	var movingPlayer *player.Player
	if t.Type == "teams" || t.Type == "doubles" || t.Type == "mixed_doubles" {
		var foundTeam *Team
		for _, team := range t.Teams {
			if team.ID == playerID {
				foundTeam = team
				break
			}
		}
		if foundTeam == nil {
			return errors.New("team is not registered in this event")
		}

		avgElo := foundTeam.AverageElo(t.Type)
		movingPlayer = &player.Player{
			ID:         foundTeam.ID,
			FirstName:  foundTeam.Name,
			LastName:   " (Team)",
			SinglesElo: avgElo,
			DoublesElo: avgElo,
		}
	} else {
		for _, p := range t.Participants {
			if p.ID == playerID {
				movingPlayer = p
				break
			}
		}
	}
	if movingPlayer == nil {
		return errors.New("player is not registered in this event")
	}

	foundSource := false
	var sourceGroupID string
	for i := range t.Groups {
		for _, p := range t.Groups[i].Players {
			if p.ID == playerID {
				foundSource = true
				sourceGroupID = t.Groups[i].ID
				break
			}
		}
		if foundSource {
			break
		}
	}

	// Seeding lock blocks reshuffling players already placed in a group, but
	// never blocks placing a still-unassigned participant (e.g. one enrolled
	// after the seeding was locked) into an existing group for the first time.
	if t.ManualSeedingLocked && foundSource {
		return errs.Invalid("cannot move player: seeding is locked")
	}

	if foundSource {
		for i := range t.Groups {
			if t.Groups[i].ID != sourceGroupID {
				continue
			}
			g := &t.Groups[i]
			newPlayers := make([]*player.Player, 0, len(g.Players)-1)
			for _, p := range g.Players {
				if p.ID != playerID {
					newPlayers = append(newPlayers, p)
				}
			}
			g.Players = newPlayers
			break
		}
	}

	if targetGroupID == "" {
		targetGroupID = sourceGroupID
	}

	foundTarget := false
	for i := range t.Groups {
		g := &t.Groups[i]
		if g.ID == targetGroupID {
			for _, p := range g.Players {
				if p.ID == playerID {
					return errs.Invalid("player is already in the target group")
				}
			}

			// Determine insertion index
			idx := targetIndex
			if idx < 0 || idx > len(g.Players) {
				idx = len(g.Players)
			}

			// Insert player at idx
			newPlayers := make([]*player.Player, 0, len(g.Players)+1)
			newPlayers = append(newPlayers, g.Players[:idx]...)
			newPlayers = append(newPlayers, movingPlayer)
			newPlayers = append(newPlayers, g.Players[idx:]...)
			g.Players = newPlayers
			foundTarget = true
			break
		}
	}

	if !foundTarget {
		return errs.NotFound("target group not found")
	}

	return nil
}

type ParticipantSnapshot struct {
	PlayerID         string
	Pin              string
	EloBeforeSingles *int16
	EloAfterSingles  *int16
	EloBeforeDoubles *int16
	EloAfterDoubles  *int16
	// Placement/PlacementBonusElo are this player's durable podium result
	// for this specific event, if any -- see SavePlacementResults.
	Placement         *string
	PlacementBonusElo *float64
}

// PlacementRecord is one durable, permanent record of a player's final
// tournament placement and the flat Elo bonus it earned in a past event --
// written once via ParticipantRepository.SavePlacementResults when the
// event finishes and never overwritten by any later tournament, so
// GetPlacementHistoryByPlayerID always has the player's full bonus history,
// not just their most recent one.
type PlacementRecord struct {
	EventID   string
	EventName string
	Placement string // "champion" | "runner_up" | "third" -- see PlacementChampion etc.
	BonusElo  float64
	Date      time.Time
}

func (t *Event) HasMatchesStarted() bool {
	for _, m := range t.Matches {
		if m.Status == StatusInProgress || m.Status == StatusFinished {
			return true
		}
	}
	return false
}
