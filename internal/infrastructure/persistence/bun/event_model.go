package bun

import (
	"time"

	"table-tennis-backend/internal/domain/event"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

type EventModel struct {
	bun.BaseModel `bun:"table:events"`

	ID                   uuid.UUID    `bun:"id,pk,type:uuid"`
	Name                 string       `bun:"name,notnull"`
	Type                 string       `bun:"type,notnull,default:'singles'"`
	Format               string       `bun:"format,notnull,default:'elimination'"`
	Status               event.Status `bun:"status,notnull,default:'in_progress'"`
	EventCategory        string       `bun:"event_category,notnull,default:'open'"`
	AgeCategory          string       `bun:"age_category,notnull,default:'open'"`
	StartDate            time.Time    `bun:"start_date,notnull"`
	EndDate              time.Time    `bun:"end_date,notnull"`
	GroupCount           int          `bun:"group_count,notnull,default:0"`
	GroupPassCount       int          `bun:"group_pass_count,notnull,default:2"`
	LosersGroupPassCount int          `bun:"losers_group_pass_count,notnull,default:0"`
	BestExtraQualifiers  int          `bun:"best_extra_qualifiers,notnull,default:0"`
	KnockoutFillSize     int          `bun:"knockout_fill_size,notnull,default:0"`
	RegistrationOpen     bool         `bun:"registration_open,notnull,default:false"`
	TournamentID         *uuid.UUID   `bun:"tournament_id,type:uuid"`
	SkipElo              bool         `bun:"skip_elo,notnull,default:false"`
	TeamFormat           string       `bun:"team_format,nullzero"`

	WinnerName            string                   `bun:"winner_name,nullzero"`
	NumTables             int                      `bun:"num_tables,notnull,default:0"`
	HasThirdPlaceMatch    bool                     `bun:"has_third_place_match,notnull,default:false"`
	KnockoutBracketsCount int                      `bun:"knockout_brackets_count,notnull,default:1"`
	Metrics               *event.TournamentMetrics `bun:"metrics,type:jsonb"`
	ManualSeedingLocked   bool                     `bun:"manual_seeding_locked,notnull,default:false"`
	SkipDivisionSplit     bool                     `bun:"skip_division_split,notnull,default:false"`
	UseGenderDivisions    bool                     `bun:"use_gender_divisions,notnull,default:false"`
	CreatedAt             time.Time                `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt             *time.Time               `bun:"updated_at,nullzero"`

	Participants []EventParticipantModel `bun:"rel:has-many,join:id=event_id"`
	Groups       []GroupModel            `bun:"rel:has-many,join:id=event_id"`
	Teams        []TeamModel             `bun:"rel:has-many,join:id=event_id"`
	Matches      []MatchModel            `bun:"rel:has-many,join:id=event_id"`
	StageRules   []StageRuleModel        `bun:"rel:has-many,join:id=event_id"`
}

// join table — no back-refs to avoid circular resolution at RegisterModel time
type EventParticipantModel struct {
	bun.BaseModel `bun:"table:event_participants"`

	EventID  uuid.UUID `bun:"event_id,pk,type:uuid"`
	PlayerID uuid.UUID `bun:"player_id,pk,type:uuid"`
	Pin      string    `bun:"pin,notnull,default:'0000'"`

	EloBeforeSingles *int16 `bun:"elo_before_singles"`
	EloBeforeDoubles *int16 `bun:"elo_before_doubles"`
	EloAfterSingles  *int16 `bun:"elo_after_singles"`
	EloAfterDoubles  *int16 `bun:"elo_after_doubles"`
	// DivisionFloor is the division hold the player entered with (0 = none).
	DivisionFloor int16 `bun:"division_floor,notnull,default:0"`

	// Placement/PlacementBonusElo are set once, when the event finishes, and
	// never touched again -- a durable record of the podium bonus this
	// player earned here, independent of whatever their rating does in
	// later tournaments. See event.PlacementRecord.
	Placement         *string  `bun:"placement"`
	PlacementBonusElo *float64 `bun:"placement_bonus_elo"`

	Player *PlayerModel `bun:"rel:belongs-to,join:player_id=id"`
}

// EventOfficialModel rows are keyed by the parent tournament's ID (or the
// event's own ID when it has no parent), so an official is shared across all
// sibling events/categories of the same tournament.
type EventOfficialModel struct {
	bun.BaseModel `bun:"table:event_officials"`

	TournamentID uuid.UUID `bun:"tournament_id,pk,type:uuid"`
	PlayerID     uuid.UUID `bun:"player_id,pk,type:uuid"`
	Pin          string    `bun:"pin,notnull"`
}

type GroupModel struct {
	bun.BaseModel `bun:"table:groups"`

	ID      uuid.UUID `bun:"id,pk,type:uuid"`
	EventID uuid.UUID `bun:"event_id,type:uuid"`
	Name    string    `bun:"name,notnull"`

	Participants []GroupParticipantModel `bun:"rel:has-many,join:id=group_id"`
}

// join table — no back-refs to avoid circular resolution at RegisterModel time
type GroupParticipantModel struct {
	bun.BaseModel `bun:"table:group_participants"`

	GroupID  uuid.UUID `bun:"group_id,pk,type:uuid"`
	PlayerID uuid.UUID `bun:"player_id,pk,type:uuid"`
	Position int       `bun:"position,notnull,default:0"`

	Player *PlayerModel `bun:"rel:belongs-to,join:player_id=id"`
}

// -------------------------
// Rule
// -------------------------
type RuleModel struct {
	bun.BaseModel `bun:"table:rules"`

	ID          uuid.UUID  `bun:"id,pk,type:uuid"`
	Name        string     `bun:"name,notnull"`
	Description string     `bun:"description"`
	CreatedAt   time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt   *time.Time `bun:"updated_at,nullzero"`
}

type TeamModel struct {
	bun.BaseModel `bun:"table:teams"`

	ID      uuid.UUID `bun:"id,pk,type:uuid"`
	EventID uuid.UUID `bun:"event_id,type:uuid"`
	Name    string    `bun:"name,notnull"`

	TeamPlayers []TeamPlayerModel `bun:"rel:has-many,join:id=team_id"`
}

type TeamPlayerModel struct {
	bun.BaseModel `bun:"table:team_players"`

	TeamID   uuid.UUID `bun:"team_id,pk,type:uuid"`
	PlayerID uuid.UUID `bun:"player_id,pk,type:uuid"`

	Player *PlayerModel `bun:"rel:belongs-to,join:player_id=id"`
}
