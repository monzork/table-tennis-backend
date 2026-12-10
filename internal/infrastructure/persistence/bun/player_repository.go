package bun

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"table-tennis-backend/internal/domain/player"
	"unicode"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// accentPairs maps accented characters (both cases) to their unaccented,
// lowercase equivalent. Used only as a SQLite fallback (local dev without
// DATABASE_URL) — PostgreSQL uses its native unaccent() extension instead
// (migration 048), which handles this in the DB rather than in Go.
var accentPairs = []struct{ from, to string }{
	{"á", "a"}, {"Á", "a"}, {"à", "a"}, {"À", "a"}, {"ä", "a"}, {"Ä", "a"}, {"â", "a"}, {"Â", "a"}, {"ã", "a"}, {"Ã", "a"},
	{"é", "e"}, {"É", "e"}, {"è", "e"}, {"È", "e"}, {"ë", "e"}, {"Ë", "e"}, {"ê", "e"}, {"Ê", "e"},
	{"í", "i"}, {"Í", "i"}, {"ì", "i"}, {"Ì", "i"}, {"ï", "i"}, {"Ï", "i"}, {"î", "i"}, {"Î", "i"},
	{"ó", "o"}, {"Ó", "o"}, {"ò", "o"}, {"Ò", "o"}, {"ö", "o"}, {"Ö", "o"}, {"ô", "o"}, {"Ô", "o"}, {"õ", "o"}, {"Õ", "o"},
	{"ú", "u"}, {"Ú", "u"}, {"ù", "u"}, {"Ù", "u"}, {"ü", "u"}, {"Ü", "u"}, {"û", "u"}, {"Û", "u"},
	{"ñ", "n"}, {"Ñ", "n"}, {"ç", "c"}, {"Ç", "c"},
}

// unaccentExprSQLite builds a SQL expression that folds case and strips the
// diacritics in accentPairs from col via nested REPLACE()+LOWER(), for
// dialects (SQLite) without a native unaccent() function.
func unaccentExprSQLite(col string) string {
	expr := col
	for _, p := range accentPairs {
		expr = fmt.Sprintf("REPLACE(%s, '%s', '%s')", expr, p.from, p.to)
	}
	return "LOWER(" + expr + ")"
}

// stripAccents removes diacritics from s (e.g. "José" -> "Jose") so search
// terms can be compared against unaccentExprSQLite'd columns.
func stripAccents(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	result, _, err := transform.String(t, s)
	if err != nil {
		return s
	}
	return result
}

// applyNameSearch AND-filters q so every whitespace-separated term in query
// must match (accent- and case-insensitively) at least one of the player's
// name columns. On PostgreSQL this is delegated entirely to the DB via the
// unaccent() extension; SQLite (local dev only) falls back to Go-side
// diacritic stripping since it has no such builtin.
func (r *PlayerRepository) applyNameSearch(q *bun.SelectQuery, query string) *bun.SelectQuery {
	if query == "" {
		return q
	}
	cols := []string{"first_name", "second_name", "last_name", "second_last_name"}
	isPG := r.db.Dialect().Name() == dialect.PG

	parts := make([]string, len(cols))
	for i, c := range cols {
		if isPG {
			parts[i] = fmt.Sprintf("unaccent(LOWER(%s)) LIKE unaccent(?)", c)
		} else {
			parts[i] = fmt.Sprintf("%s LIKE ?", unaccentExprSQLite(c))
		}
	}
	condition := "(" + strings.Join(parts, " OR ") + ")"

	terms := strings.Fields(strings.ToLower(query))
	for _, term := range terms {
		pattern := term
		if !isPG {
			pattern = stripAccents(term)
		}
		pattern = "%" + pattern + "%"
		q = q.Where(condition, pattern, pattern, pattern, pattern)
	}
	return q
}

type PlayerRepository struct {
	db *bun.DB
}

func NewPlayerRepository(db *bun.DB) *PlayerRepository {
	return &PlayerRepository{db: db}
}

// parseNullableUUID parses an optional account-ID string (guardian or
// claimant) into the nullable *uuid.UUID the model layer stores.
func parseNullableUUID(id *string) (*uuid.UUID, error) {
	if id == nil || *id == "" {
		return nil, nil
	}
	uid, err := uuid.Parse(*id)
	if err != nil {
		return nil, err
	}
	return &uid, nil
}

func (r *PlayerRepository) Save(ctx context.Context, p *player.Player) error {
	id, err := uuid.Parse(p.ID)
	if err != nil {
		return err
	}
	guardianID, err := parseNullableUUID(p.GuardianAccountID)
	if err != nil {
		return err
	}
	claimedByID, err := parseNullableUUID(p.ClaimedByAccountID)
	if err != nil {
		return err
	}
	model := &PlayerModel{
		ID:                         id,
		FirstName:                  p.FirstName,
		SecondName:                 p.SecondName,
		LastName:                   p.LastName,
		SecondLastName:             p.SecondLastName,
		Birthdate:                  p.Birthdate,
		Gender:                     p.Gender,
		SinglesElo:                 p.SinglesElo,
		DivisionFloor:              p.DivisionFloor,
		DivisionProtection:         p.DivisionProtection,
		DivisionBuffer:             p.DivisionBuffer,
		DoublesElo:                 p.DoublesElo,
		SinglesEloU11:              p.SinglesEloU11,
		DoublesEloU11:              p.DoublesEloU11,
		SinglesEloU13:              p.SinglesEloU13,
		DoublesEloU13:              p.DoublesEloU13,
		SinglesEloU15:              p.SinglesEloU15,
		DoublesEloU15:              p.DoublesEloU15,
		SinglesEloU17:              p.SinglesEloU17,
		DoublesEloU17:              p.DoublesEloU17,
		Country:                    p.Country,
		Department:                 p.Department,
		WhatsAppNumber:             p.WhatsAppNumber,
		NationalID:                 p.NationalID,
		IDFrontPath:                p.IDFrontPath,
		IDBackPath:                 p.IDBackPath,
		GuardianAccountID:          guardianID,
		ClaimedByAccountID:         claimedByID,
		MissedFederatedTournaments: p.MissedFederatedTournaments,
		Inactive:                   p.Inactive,
		FloorSingles:               p.FloorSingles,
		FloorDoubles:               p.FloorDoubles,
		LostToInactivitySingles:    p.LostToInactivitySingles,
		LostToInactivityDoubles:    p.LostToInactivityDoubles,
	}

	_, err = ExtractDB(ctx, r.db).NewInsert().Model(model).
		On("CONFLICT (id) DO UPDATE").
		Set("first_name = EXCLUDED.first_name, second_name = EXCLUDED.second_name, last_name = EXCLUDED.last_name, second_last_name = EXCLUDED.second_last_name, birthdate = EXCLUDED.birthdate, gender = EXCLUDED.gender, singles_elo = EXCLUDED.singles_elo, doubles_elo = EXCLUDED.doubles_elo, singles_elo_u11 = EXCLUDED.singles_elo_u11, doubles_elo_u11 = EXCLUDED.doubles_elo_u11, singles_elo_u13 = EXCLUDED.singles_elo_u13, doubles_elo_u13 = EXCLUDED.doubles_elo_u13, singles_elo_u15 = EXCLUDED.singles_elo_u15, doubles_elo_u15 = EXCLUDED.doubles_elo_u15, singles_elo_u17 = EXCLUDED.singles_elo_u17, doubles_elo_u17 = EXCLUDED.doubles_elo_u17, country = EXCLUDED.country, whatsapp_number = EXCLUDED.whatsapp_number, department = EXCLUDED.department, national_id = EXCLUDED.national_id, id_front_path = EXCLUDED.id_front_path, id_back_path = EXCLUDED.id_back_path, guardian_account_id = EXCLUDED.guardian_account_id, claimed_by_account_id = EXCLUDED.claimed_by_account_id, missed_federated_tournaments = EXCLUDED.missed_federated_tournaments, inactive = EXCLUDED.inactive, inactivity_floor_singles = EXCLUDED.inactivity_floor_singles, inactivity_floor_doubles = EXCLUDED.inactivity_floor_doubles, lost_to_inactivity_singles = EXCLUDED.lost_to_inactivity_singles, lost_to_inactivity_doubles = EXCLUDED.lost_to_inactivity_doubles").
		Exec(ctx)

	return err
}

func (r *PlayerRepository) GetAllSingles(ctx context.Context) ([]*player.Player, error) {
	var models []PlayerModel
	err := ExtractDB(ctx, r.db).NewSelect().Model(&models).OrderExpr("singles_elo DESC, id").Scan(ctx)

	if err != nil {
		return nil, err
	}
	return r.mapModelsToDomain(models), nil
}

func (r *PlayerRepository) GetAllDoubles(ctx context.Context) ([]*player.Player, error) {
	var models []PlayerModel
	err := ExtractDB(ctx, r.db).NewSelect().Model(&models).OrderExpr("doubles_elo DESC, id").Scan(ctx)

	if err != nil {
		return nil, err
	}
	return r.mapModelsToDomain(models), nil
}

func (r *PlayerRepository) GetAll(ctx context.Context) ([]*player.Player, error) {
	return r.GetAllSingles(ctx)
}

func (r *PlayerRepository) mapModelsToDomain(models []PlayerModel) []*player.Player {
	players := make([]*player.Player, len(models))
	for i, m := range models {
		players[i] = modelToPlayer(&m)
	}
	return players
}

func modelToPlayer(m *PlayerModel) *player.Player {
	var guardianID *string
	if m.GuardianAccountID != nil {
		s := m.GuardianAccountID.String()
		guardianID = &s
	}
	var claimedByID *string
	if m.ClaimedByAccountID != nil {
		s := m.ClaimedByAccountID.String()
		claimedByID = &s
	}
	return &player.Player{
		ID:                         m.ID.String(),
		FirstName:                  m.FirstName,
		SecondName:                 m.SecondName,
		LastName:                   m.LastName,
		SecondLastName:             m.SecondLastName,
		Birthdate:                  m.Birthdate,
		Gender:                     m.Gender,
		SinglesElo:                 m.SinglesElo,
		DivisionFloor:              m.DivisionFloor,
		DivisionProtection:         m.DivisionProtection,
		DivisionBuffer:             m.DivisionBuffer,
		DoublesElo:                 m.DoublesElo,
		SinglesEloU11:              m.SinglesEloU11,
		DoublesEloU11:              m.DoublesEloU11,
		SinglesEloU13:              m.SinglesEloU13,
		DoublesEloU13:              m.DoublesEloU13,
		SinglesEloU15:              m.SinglesEloU15,
		DoublesEloU15:              m.DoublesEloU15,
		SinglesEloU17:              m.SinglesEloU17,
		DoublesEloU17:              m.DoublesEloU17,
		Country:                    m.Country,
		Department:                 m.Department,
		WhatsAppNumber:             m.WhatsAppNumber,
		NationalID:                 m.NationalID,
		IDFrontPath:                m.IDFrontPath,
		IDBackPath:                 m.IDBackPath,
		GuardianAccountID:          guardianID,
		ClaimedByAccountID:         claimedByID,
		MissedFederatedTournaments: m.MissedFederatedTournaments,
		Inactive:                   m.Inactive,
		FloorSingles:               m.FloorSingles,
		FloorDoubles:               m.FloorDoubles,
		LostToInactivitySingles:    m.LostToInactivitySingles,
		LostToInactivityDoubles:    m.LostToInactivityDoubles,
	}
}

// modelToPlayerOrEmpty is modelToPlayer but returns an empty Player instead
// of panicking when pm is nil, for join queries where the player row may be
// absent (e.g. a team slot with no player assigned yet).
func modelToPlayerOrEmpty(pm *PlayerModel) *player.Player {
	if pm == nil {
		return &player.Player{}
	}
	return modelToPlayer(pm)
}

func (r *PlayerRepository) GetById(ctx context.Context, id string) (*player.Player, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	var model PlayerModel
	err = ExtractDB(ctx, r.db).NewSelect().Model(&model).Where("id = ?", uid).Scan(ctx)

	if err != nil {
		return nil, err
	}

	return modelToPlayer(&model), nil
}

func (r *PlayerRepository) GetByIDs(ctx context.Context, ids []string) ([]*player.Player, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	uids := make([]uuid.UUID, 0, len(ids))
	for _, idStr := range ids {
		if uid, err := uuid.Parse(idStr); err == nil {
			uids = append(uids, uid)
		}
	}
	if len(uids) == 0 {
		return nil, nil
	}
	var models []PlayerModel
	q := ExtractDB(ctx, r.db).NewSelect().Model(&models).Where("id IN (?)", bun.List(uids))
	// Inside a transaction the rows are about to be rewritten (final Elo): lock
	// them so two events finishing together can't overwrite each other's change.
	if _, inTx := ctx.Value(txKey{}).(bun.Tx); inTx && r.db.Dialect().Name() == dialect.PG {
		q = q.OrderExpr("id").For("UPDATE")
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	return r.mapModelsToDomain(models), nil
}

func (r *PlayerRepository) Delete(ctx context.Context, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewDelete().Model((*PlayerModel)(nil)).Where("id = ?", uid).Exec(ctx)
	return err
}

func (r *PlayerRepository) Search(ctx context.Context, query string) ([]*player.Player, error) {
	var models []PlayerModel
	q := r.applyNameSearch(ExtractDB(ctx, r.db).NewSelect().Model(&models).OrderExpr("singles_elo DESC, id"), query)
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	return r.mapModelsToDomain(models), nil
}

// SearchForSelection is a lighter-weight variant of Search for the participant
// selection cards UI, which only ever renders name, gender and singles Elo —
// it also carries guardian_account_id/claimed_by_account_id so callers (e.g.
// the guardian claim-search flow) can filter out already-linked players.
func (r *PlayerRepository) SearchForSelection(ctx context.Context, query, gender string) ([]*player.Player, error) {
	var models []PlayerModel
	q := r.applyNameSearch(ExtractDB(ctx, r.db).NewSelect().
		Model(&models).
		Column("id", "first_name", "second_name", "last_name", "second_last_name", "gender", "singles_elo", "guardian_account_id", "claimed_by_account_id").
		OrderBy("singles_elo", bun.OrderDesc), query)
	if gender != "" {
		q = q.Where("gender = ?", gender)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	return r.mapModelsToDomain(models), nil
}

func (r *PlayerRepository) SaveMultiple(ctx context.Context, players []*player.Player) error {
	if len(players) == 0 {
		return nil
	}
	models := make([]PlayerModel, len(players))
	for i, p := range players {
		id, err := uuid.Parse(p.ID)
		if err != nil {
			return err
		}
		guardianID, err := parseNullableUUID(p.GuardianAccountID)
		if err != nil {
			return err
		}
		claimedByID, err := parseNullableUUID(p.ClaimedByAccountID)
		if err != nil {
			return err
		}
		models[i] = PlayerModel{
			ID:                         id,
			FirstName:                  p.FirstName,
			SecondName:                 p.SecondName,
			LastName:                   p.LastName,
			SecondLastName:             p.SecondLastName,
			Birthdate:                  p.Birthdate,
			Gender:                     p.Gender,
			SinglesElo:                 p.SinglesElo,
			DivisionFloor:              p.DivisionFloor,
			DivisionProtection:         p.DivisionProtection,
			DivisionBuffer:             p.DivisionBuffer,
			DoublesElo:                 p.DoublesElo,
			SinglesEloU11:              p.SinglesEloU11,
			DoublesEloU11:              p.DoublesEloU11,
			SinglesEloU13:              p.SinglesEloU13,
			DoublesEloU13:              p.DoublesEloU13,
			SinglesEloU15:              p.SinglesEloU15,
			DoublesEloU15:              p.DoublesEloU15,
			SinglesEloU17:              p.SinglesEloU17,
			DoublesEloU17:              p.DoublesEloU17,
			Country:                    p.Country,
			Department:                 p.Department,
			WhatsAppNumber:             p.WhatsAppNumber,
			NationalID:                 p.NationalID,
			IDFrontPath:                p.IDFrontPath,
			IDBackPath:                 p.IDBackPath,
			GuardianAccountID:          guardianID,
			ClaimedByAccountID:         claimedByID,
			MissedFederatedTournaments: p.MissedFederatedTournaments,
			Inactive:                   p.Inactive,
			FloorSingles:               p.FloorSingles,
			FloorDoubles:               p.FloorDoubles,
			LostToInactivitySingles:    p.LostToInactivitySingles,
			LostToInactivityDoubles:    p.LostToInactivityDoubles,
		}
	}

	_, err := ExtractDB(ctx, r.db).NewInsert().Model(&models).
		On("CONFLICT (id) DO UPDATE").
		Set("first_name = EXCLUDED.first_name, second_name = EXCLUDED.second_name, last_name = EXCLUDED.last_name, second_last_name = EXCLUDED.second_last_name, birthdate = EXCLUDED.birthdate, gender = EXCLUDED.gender, singles_elo = EXCLUDED.singles_elo, doubles_elo = EXCLUDED.doubles_elo, singles_elo_u11 = EXCLUDED.singles_elo_u11, doubles_elo_u11 = EXCLUDED.doubles_elo_u11, singles_elo_u13 = EXCLUDED.singles_elo_u13, doubles_elo_u13 = EXCLUDED.doubles_elo_u13, singles_elo_u15 = EXCLUDED.singles_elo_u15, doubles_elo_u15 = EXCLUDED.doubles_elo_u15, singles_elo_u17 = EXCLUDED.singles_elo_u17, doubles_elo_u17 = EXCLUDED.doubles_elo_u17, country = EXCLUDED.country, whatsapp_number = EXCLUDED.whatsapp_number, department = EXCLUDED.department, national_id = EXCLUDED.national_id, id_front_path = EXCLUDED.id_front_path, id_back_path = EXCLUDED.id_back_path, guardian_account_id = EXCLUDED.guardian_account_id, claimed_by_account_id = EXCLUDED.claimed_by_account_id, missed_federated_tournaments = EXCLUDED.missed_federated_tournaments, inactive = EXCLUDED.inactive, inactivity_floor_singles = EXCLUDED.inactivity_floor_singles, inactivity_floor_doubles = EXCLUDED.inactivity_floor_doubles, lost_to_inactivity_singles = EXCLUDED.lost_to_inactivity_singles, lost_to_inactivity_doubles = EXCLUDED.lost_to_inactivity_doubles").
		Exec(ctx)
	return err
}

// UpdateElo writes only singles_elo/doubles_elo for each player, leaving
// every other column alone — unlike Save/SaveMultiple's full-row upsert,
// which silently blanks out any field the caller's Player struct didn't
// have populated (e.g. second_name, second_last_name). Done as a single
// bulk statement rather than one UPDATE per player to avoid N round-trips
// when recalculating Elo for a whole event's roster.
func (r *PlayerRepository) UpdateElo(ctx context.Context, players []*player.Player) error {
	if len(players) == 0 {
		return nil
	}
	models := make([]*PlayerModel, len(players))
	for i, p := range players {
		id, err := uuid.Parse(p.ID)
		if err != nil {
			return err
		}
		models[i] = &PlayerModel{ID: id, SinglesElo: p.SinglesElo, DoublesElo: p.DoublesElo}
	}
	_, err := ExtractDB(ctx, r.db).NewUpdate().
		Model(&models).
		Column("singles_elo", "doubles_elo").
		Bulk().
		Exec(ctx)
	return err
}

// eloColumnsForCategory returns the (singles, doubles) DB column names
// holding Elo for the given age category, defaulting unknown/empty/"open"
// to the existing Open columns -- mirrors player.Player.EloFor/UpdateEloFor.
func eloColumnsForCategory(ageCategory string) (singlesCol, doublesCol string) {
	switch ageCategory {
	case "u11":
		return "singles_elo_u11", "doubles_elo_u11"
	case "u13":
		return "singles_elo_u13", "doubles_elo_u13"
	case "u15":
		return "singles_elo_u15", "doubles_elo_u15"
	case "u17":
		return "singles_elo_u17", "doubles_elo_u17"
	default:
		return "singles_elo", "doubles_elo"
	}
}

// UpdateEloForCategory writes only the Elo column pair for the given age
// category (see eloColumnsForCategory) for each player, in a single bulk
// statement -- same rationale and .Column(...)-restricted-Bulk() pattern as
// UpdateElo, generalized across age brackets so it never touches any other
// category's (or Open's) Elo columns.
func (r *PlayerRepository) UpdateEloForCategory(ctx context.Context, ageCategory string, players []*player.Player) error {
	if len(players) == 0 {
		return nil
	}
	singlesCol, doublesCol := eloColumnsForCategory(ageCategory)

	models := make([]*PlayerModel, len(players))
	for i, p := range players {
		id, err := uuid.Parse(p.ID)
		if err != nil {
			return err
		}
		singles, doubles := p.EloFor(ageCategory, "singles"), p.EloFor(ageCategory, "doubles")
		m := &PlayerModel{ID: id}
		switch ageCategory {
		case "u11":
			m.SinglesEloU11, m.DoublesEloU11 = singles, doubles
		case "u13":
			m.SinglesEloU13, m.DoublesEloU13 = singles, doubles
		case "u15":
			m.SinglesEloU15, m.DoublesEloU15 = singles, doubles
		case "u17":
			m.SinglesEloU17, m.DoublesEloU17 = singles, doubles
		default:
			m.SinglesElo, m.DoublesElo = singles, doubles
		}
		models[i] = m
	}
	_, err := ExtractDB(ctx, r.db).NewUpdate().
		Model(&models).
		Column(singlesCol, doublesCol).
		Bulk().
		Exec(ctx)
	return err
}

// UpdateInactivity writes singles_elo/doubles_elo/missed_federated_tournaments/inactive/
// inactivity_floor_singles/inactivity_floor_doubles/lost_to_inactivity_singles/
// lost_to_inactivity_doubles for each player in a single bulk statement --
// see UpdateElo above for why this only touches these columns instead of
// doing a full-row Save.
func (r *PlayerRepository) UpdateInactivity(ctx context.Context, players []*player.Player) error {
	if len(players) == 0 {
		return nil
	}
	models := make([]*PlayerModel, len(players))
	for i, p := range players {
		id, err := uuid.Parse(p.ID)
		if err != nil {
			return err
		}
		models[i] = &PlayerModel{
			ID:                         id,
			SinglesElo:                 p.SinglesElo,
			DoublesElo:                 p.DoublesElo,
			MissedFederatedTournaments: p.MissedFederatedTournaments,
			Inactive:                   p.Inactive,
			FloorSingles:               p.FloorSingles,
			FloorDoubles:               p.FloorDoubles,
			LostToInactivitySingles:    p.LostToInactivitySingles,
			LostToInactivityDoubles:    p.LostToInactivityDoubles,
		}
	}
	_, err := ExtractDB(ctx, r.db).NewUpdate().
		Model(&models).
		Column("singles_elo", "doubles_elo", "missed_federated_tournaments", "inactive", "inactivity_floor_singles", "inactivity_floor_doubles", "lost_to_inactivity_singles", "lost_to_inactivity_doubles").
		Bulk().
		Exec(ctx)
	return err
}

// GetByGuardianAccountID returns every player linked to the given guardian
// Account (a parent's children plus any adult players an admin has linked
// directly to their own account).
func (r *PlayerRepository) GetByGuardianAccountID(ctx context.Context, accountID string) ([]*player.Player, error) {
	aid, err := uuid.Parse(accountID)
	if err != nil {
		return nil, err
	}
	var models []PlayerModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&models).Where("guardian_account_id = ?", aid).Scan(ctx); err != nil {
		return nil, err
	}
	return r.mapModelsToDomain(models), nil
}

// FindByName matches the four name parts case-insensitively in SQL instead of
// loading every player. Blank second names match NULL and empty columns.
func (r *PlayerRepository) FindByName(ctx context.Context, firstName, secondName, lastName, secondLastName, country string) (*player.Player, error) {
	q := ExtractDB(ctx, r.db).NewSelect().Model((*PlayerModel)(nil)).
		Where("LOWER(first_name) = LOWER(?)", firstName).
		Where("LOWER(COALESCE(second_name, '')) = LOWER(?)", secondName).
		Where("LOWER(last_name) = LOWER(?)", lastName).
		Where("LOWER(COALESCE(second_last_name, '')) = LOWER(?)", secondLastName)
	if country != "" {
		q = q.Where("UPPER(COALESCE(country, '')) = UPPER(?)", country)
	}
	var m PlayerModel
	err := q.OrderExpr("singles_elo DESC, id").Limit(1).Scan(ctx, &m)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return modelToPlayer(&m), nil
}

// GetClaimed lists the players somebody has claimed, in one filtered query.
func (r *PlayerRepository) GetClaimed(ctx context.Context) ([]*player.Player, error) {
	var models []PlayerModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&models).
		Where("claimed_by_account_id IS NOT NULL").OrderExpr("id").Scan(ctx); err != nil {
		return nil, err
	}
	return r.mapModelsToDomain(models), nil
}

// UpdateDivisionHolds writes only the division hold columns.
func (r *PlayerRepository) UpdateDivisionHolds(ctx context.Context, players []*player.Player) error {
	if len(players) == 0 {
		return nil
	}
	models := make([]*PlayerModel, len(players))
	for i, p := range players {
		id, err := uuid.Parse(p.ID)
		if err != nil {
			return err
		}
		models[i] = &PlayerModel{ID: id, DivisionFloor: p.DivisionFloor, DivisionProtection: p.DivisionProtection, DivisionBuffer: p.DivisionBuffer}
	}
	_, err := ExtractDB(ctx, r.db).NewUpdate().
		Model(&models).
		Column("division_floor", "division_protection", "division_buffer").
		Bulk().
		Exec(ctx)
	return err
}

// ApplyDivisionBuffer sets the margin of every player holding a division.
func (r *PlayerRepository) ApplyDivisionBuffer(ctx context.Context, buffer int16) error {
	_, err := ExtractDB(ctx, r.db).NewUpdate().
		TableExpr("players").
		Set("division_buffer = ?", buffer).
		Where("division_floor > 0").
		Exec(ctx)
	return err
}

// Standing counts instead of loading the ranking. Ties are ordered by ID, as in
// GetAllSingles and GetAllDoubles.
func (r *PlayerRepository) Standing(ctx context.Context, playerID, rankType string) (int, int, error) {
	column := bun.Ident("singles_elo")
	if rankType == "doubles" {
		column = bun.Ident("doubles_elo")
	}
	db := ExtractDB(ctx, r.db)
	ranked := func() *bun.SelectQuery {
		return db.NewSelect().Model((*PlayerModel)(nil)).Where("inactive = ?", false)
	}
	mine := db.NewSelect().Model((*PlayerModel)(nil)).ColumnExpr("?", column).Where("id = ?", playerID)

	var total, ahead, present int
	err := together(ctx,
		func(ctx context.Context) (err error) {
			total, err = countRows(ctx, ranked())
			return err
		},
		func(ctx context.Context) (err error) {
			ahead, err = countRows(ctx, ranked().Where("(? > (?) OR (? = (?) AND id < ?))", column, mine, column, mine, playerID))
			return err
		},
		func(ctx context.Context) (err error) {
			present, err = countRows(ctx, ranked().Where("id = ?", playerID))
			return err
		},
	)
	if err != nil || present == 0 {
		return 0, total, err
	}
	return ahead + 1, total, nil
}
