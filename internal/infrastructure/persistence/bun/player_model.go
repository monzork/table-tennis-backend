package bun

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

type PlayerModel struct {
	bun.BaseModel `bun:"table:players"`

	ID                 uuid.UUID  `bun:"id,pk,type:uuid"`
	FirstName          string     `bun:"first_name,notnull"`
	SecondName         string     `bun:"second_name,nullzero"`
	LastName           string     `bun:"last_name,notnull"`
	SecondLastName     string     `bun:"second_last_name,nullzero"`
	Birthdate          time.Time  `bun:"birthdate,notnull"`
	Gender             string     `bun:"gender,notnull,default:'M'"`
	SinglesElo         int16      `bun:"singles_elo,notnull,default:1000"`
	DoublesElo         int16      `bun:"doubles_elo,notnull,default:1000"`
	DivisionFloor      int16      `bun:"division_floor,notnull,default:0"`
	DivisionProtection int16      `bun:"division_protection,notnull,default:0"`
	DivisionBuffer     int16      `bun:"division_buffer,notnull,default:0"`
	Country            string     `bun:"country,notnull"`
	Department         string     `bun:"department,nullzero"`
	WhatsAppNumber     string     `bun:"whatsapp_number,nullzero"`
	NationalID         string     `bun:"national_id,nullzero"`
	IDFrontPath        string     `bun:"id_front_path,nullzero"`
	IDBackPath         string     `bun:"id_back_path,nullzero"`
	GuardianAccountID  *uuid.UUID `bun:"guardian_account_id,type:uuid"`
	ClaimedByAccountID *uuid.UUID `bun:"claimed_by_account_id,type:uuid"`
	CreatedAt          time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt          *time.Time `bun:"updated_at,nullzero"`

	MissedFederatedTournaments int16  `bun:"missed_federated_tournaments,notnull,default:0"`
	Inactive                   bool   `bun:"inactive,notnull,default:false"`
	FloorSingles               *int16 `bun:"inactivity_floor_singles"`
	FloorDoubles               *int16 `bun:"inactivity_floor_doubles"`
	LostToInactivitySingles    int16  `bun:"lost_to_inactivity_singles,notnull,default:0"`
	LostToInactivityDoubles    int16  `bun:"lost_to_inactivity_doubles,notnull,default:0"`

	SinglesEloU11 int16 `bun:"singles_elo_u11,notnull,default:1000"`
	DoublesEloU11 int16 `bun:"doubles_elo_u11,notnull,default:1000"`
	SinglesEloU13 int16 `bun:"singles_elo_u13,notnull,default:1000"`
	DoublesEloU13 int16 `bun:"doubles_elo_u13,notnull,default:1000"`
	SinglesEloU15 int16 `bun:"singles_elo_u15,notnull,default:1000"`
	DoublesEloU15 int16 `bun:"doubles_elo_u15,notnull,default:1000"`
	SinglesEloU19 int16 `bun:"singles_elo_u19,notnull,default:1000"`
	DoublesEloU19 int16 `bun:"doubles_elo_u19,notnull,default:1000"`
}

func (m *PlayerModel) FullName() string {
	return m.FirstName + " " + m.LastName
}
