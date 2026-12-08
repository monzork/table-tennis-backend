package bun

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

func (r *EventRepository) UpdateParticipantElo(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewUpdate().
		TableExpr("event_participants").
		Set("elo_after_singles = ?, elo_after_doubles = ?", singlesElo, doublesElo).
		Where("event_id = ? AND player_id = ?", tID, pID).
		Exec(ctx)
	return err
}

// UpdateParticipantEloBefore corrects the Elo snapshot a participant was seeded
// with for this event (elo_before_singles/doubles), e.g. when the player's
// stored Elo was fixed after they were already registered.
func (r *EventRepository) UpdateParticipantEloBefore(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewUpdate().
		TableExpr("event_participants").
		Set("elo_before_singles = ?, elo_before_doubles = ?", singlesElo, doublesElo).
		Where("event_id = ? AND player_id = ?", tID, pID).
		Exec(ctx)
	return err
}

// UpdateParticipantsElo writes elo_after_singles/elo_after_doubles for every
// given player's row in this event in a single bulk statement rather than
// one UPDATE per player, to avoid N round-trips when finalizing Elo for a
// whole event's roster (see PlayerRepository.UpdateElo for the same pattern).
// ageCategory selects which of the player's Elo pools (see
// player.Player.EloFor) is written -- since each event_participants row
// belongs to exactly one event, which has exactly one age category, these
// columns always mean "the Elo pool that event's age category dictates",
// not necessarily the Open rating.
func (r *EventRepository) UpdateParticipantsElo(ctx context.Context, tournamentID string, ageCategory string, players []*player.Player) error {
	if len(players) == 0 {
		return nil
	}
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return err
	}

	models := make([]*EventParticipantModel, len(players))
	for i, p := range players {
		pID, err := uuid.Parse(p.ID)
		if err != nil {
			return err
		}
		singles, doubles := p.EloFor(ageCategory, "singles"), p.EloFor(ageCategory, "doubles")
		models[i] = &EventParticipantModel{EventID: tID, PlayerID: pID, EloAfterSingles: &singles, EloAfterDoubles: &doubles}
	}

	_, err = ExtractDB(ctx, r.db).NewUpdate().
		Model(&models).
		Column("elo_after_singles", "elo_after_doubles").
		Bulk().
		Exec(ctx)
	return err
}

// AddParticipant inserts a single player into event_participants, e.g. to
// enroll a newly-created player into a event outside of event creation.
func (r *EventRepository) AddParticipant(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	pinCode, err := r.generateUniqueParticipantPIN(ctx, tID)
	if err != nil {
		return err
	}
	model := &EventParticipantModel{
		EventID:          tID,
		PlayerID:         pID,
		Pin:              pinCode,
		EloBeforeSingles: &singlesElo,
		EloBeforeDoubles: &doublesElo,
	}
	var pm PlayerModel
	var ageCategory string
	err = ExtractDB(ctx, r.db).NewSelect().Model(&pm).Where("id = ?", pID).Scan(ctx)
	if err == nil {
		err = ExtractDB(ctx, r.db).NewSelect().TableExpr("events").Column("age_category").Where("id = ?", tID).Scan(ctx, &ageCategory)
	}
	switch {
	case err == nil:
		model.DivisionFloor = modelToPlayer(&pm).EntryDivisionFloor(ageCategory)
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewInsert().Model(model).Ignore().Exec(ctx)
	return err
}

// GetPreviousEloSnapshots returns each player's elo_before_<rankType> value
// from the single most recently finished tournament in the given age
// category ("open" or one of event.OrderedAgeCategories' youth brackets) --
// every child event sharing that tournament's tournament_id (or, for a
// standalone event with no parent tournament, just that one event). This is
// a global cutoff shared by every player, not each player's own latest
// event, so the rank-movement arrow always reflects "how did the last
// tournament change your rank" -- a player absent from that tournament
// simply has no arrow, rather than falling back to an older one. Players
// with no finished event in scope are absent from the map. Dedupes in Go
// rather than SQL DISTINCT ON, which SQLite (used in tests) doesn't
// support. The elo_before/after_singles/doubles columns themselves are not
// age-category-specific -- each event_participants row already belongs to
// exactly one event with exactly one age category, so scoping by
// e.age_category is what selects the right pool, not the column names.
func (r *EventRepository) GetPreviousEloSnapshots(ctx context.Context, rankType string, ageCategory string) (map[string]int16, error) {
	if ageCategory == "" {
		ageCategory = "open"
	}
	beforeCol, afterCol := "elo_before_singles", "elo_after_singles"
	if rankType == "doubles" {
		beforeCol, afterCol = "elo_before_doubles", "elo_after_doubles"
	}

	// The Open board also moves with the adult age-group events.
	ageCond, ageArg := "e.age_category = ?", ageCategory
	if ageCategory == "open" {
		ageCond, ageArg = "e.age_category NOT LIKE ?", "u%"
	}

	type latestEventRow struct {
		EventID      uuid.UUID     `bun:"event_id"`
		TournamentID uuid.NullUUID `bun:"tournament_id"`
	}
	var latest latestEventRow
	err := ExtractDB(ctx, r.db).NewSelect().
		TableExpr("event_participants AS ep").
		Join("JOIN events AS e ON e.id = ep.event_id").
		ColumnExpr("e.id AS event_id").
		ColumnExpr("e.tournament_id AS tournament_id").
		Where(fmt.Sprintf("ep.%s IS NOT NULL", beforeCol)).
		Where(fmt.Sprintf("ep.%s IS NOT NULL", afterCol)).
		Where(ageCond, ageArg).
		OrderExpr("e.start_date DESC").
		Limit(1).
		Scan(ctx, &latest)
	if err == sql.ErrNoRows {
		return map[string]int16{}, nil
	}
	if err != nil {
		return nil, err
	}

	type eloSnapshotRow struct {
		PlayerID uuid.UUID `bun:"player_id"`
		Elo      int16     `bun:"elo"`
	}
	var rows []eloSnapshotRow

	q := ExtractDB(ctx, r.db).NewSelect().
		TableExpr("event_participants AS ep").
		Join("JOIN events AS e ON e.id = ep.event_id").
		ColumnExpr("ep.player_id AS player_id").
		ColumnExpr(fmt.Sprintf("ep.%s AS elo", beforeCol)).
		Where(fmt.Sprintf("ep.%s IS NOT NULL", beforeCol)).
		Where(fmt.Sprintf("ep.%s IS NOT NULL", afterCol)).
		Where(ageCond, ageArg)
	if latest.TournamentID.Valid {
		q = q.Where("e.tournament_id = ?", latest.TournamentID.UUID)
	} else {
		q = q.Where("e.id = ?", latest.EventID)
	}
	if err := q.Scan(ctx, &rows); err != nil {
		return nil, err
	}

	out := make(map[string]int16, len(rows))
	for _, row := range rows {
		out[row.PlayerID.String()] = row.Elo // one row per player per event within the single latest tournament.
	}
	return out, nil
}

// SavePlacementResults persists each player's final tournament placement
// and Elo bonus for this event onto its event_participants row -- written
// once when the event finishes and never touched again by any later
// tournament, so it's a durable record of exactly where those bonus points
// came from (see event.PlacementRecord). Done as a single bulk statement
// rather than one UPDATE per player to avoid N round-trips (see
// PlayerRepository.UpdateElo for the same pattern); an invalid player ID
// within results is skipped rather than failing the whole batch.
func (r *EventRepository) SavePlacementResults(ctx context.Context, eventID string, results map[string]event.PlacementDetail) error {
	if len(results) == 0 {
		return nil
	}
	eID, err := uuid.Parse(eventID)
	if err != nil {
		return err
	}
	models := make([]*EventParticipantModel, 0, len(results))
	for playerID, detail := range results {
		pID, err := uuid.Parse(playerID)
		if err != nil {
			continue
		}
		placement, bonus := detail.Placement, detail.BonusElo
		models = append(models, &EventParticipantModel{EventID: eID, PlayerID: pID, Placement: &placement, PlacementBonusElo: &bonus})
	}
	if len(models) == 0 {
		return nil
	}

	_, err = ExtractDB(ctx, r.db).NewUpdate().
		Model(&models).
		Column("placement", "placement_bonus_elo").
		Bulk().
		Exec(ctx)
	return err
}

// GetPlacementHistoryByPlayerID returns every placement bonus a player has
// ever earned, across every event, newest tournament first.
func (r *EventRepository) GetPlacementHistoryByPlayerID(ctx context.Context, playerID string) ([]event.PlacementRecord, error) {
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return nil, err
	}

	type row struct {
		EventID   uuid.UUID `bun:"event_id"`
		EventName string    `bun:"event_name"`
		Placement string    `bun:"placement"`
		BonusElo  float64   `bun:"placement_bonus_elo"`
		StartDate time.Time `bun:"start_date"`
	}
	var rows []row
	if err := ExtractDB(ctx, r.db).NewSelect().
		TableExpr("event_participants AS ep").
		Join("JOIN events AS e ON e.id = ep.event_id").
		ColumnExpr("ep.event_id AS event_id").
		ColumnExpr("e.name AS event_name").
		ColumnExpr("ep.placement AS placement").
		ColumnExpr("ep.placement_bonus_elo AS placement_bonus_elo").
		ColumnExpr("e.start_date AS start_date").
		Where("ep.player_id = ? AND ep.placement_bonus_elo IS NOT NULL", pID).
		OrderExpr("e.start_date DESC").
		Scan(ctx, &rows); err != nil {
		return nil, err
	}

	out := make([]event.PlacementRecord, len(rows))
	for i, rw := range rows {
		out[i] = event.PlacementRecord{
			EventID:   rw.EventID.String(),
			EventName: rw.EventName,
			Placement: rw.Placement,
			BonusElo:  rw.BonusElo,
			Date:      rw.StartDate,
		}
	}
	return out, nil
}

// RemoveParticipant deletes a player from event_participants and any group they belong to.
func (r *EventRepository) RemoveParticipant(ctx context.Context, tournamentID string, playerID string) error {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	return RunInTx(ctx, r.db, func(ctx context.Context, tx bun.Tx) error {
		// Remove from group participants
		if _, err := tx.NewDelete().TableExpr("group_participants").
			Where("player_id = ? AND group_id IN (SELECT id FROM groups WHERE event_id = ?)", pID, tID).
			Exec(ctx); err != nil {
			return err
		}
		// Remove from event participants
		_, err = tx.NewDelete().TableExpr("event_participants").
			Where("event_id = ? AND player_id = ?", tID, pID).
			Exec(ctx)
		if err != nil {
			return err
		}
		return nil
	})
}

func (r *EventRepository) GetParticipantSnapshots(ctx context.Context, tournamentID string) ([]event.ParticipantSnapshot, error) {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return nil, err
	}

	var snapshots []EventParticipantModel
	err = ExtractDB(ctx, r.db).NewSelect().
		Model(&snapshots).
		Where("event_id = ?", tID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	domainSnaps := make([]event.ParticipantSnapshot, len(snapshots))
	for i, s := range snapshots {
		domainSnaps[i] = snapshotToDomain(s)
	}
	return domainSnaps, nil
}

func snapshotToDomain(s EventParticipantModel) event.ParticipantSnapshot {
	return event.ParticipantSnapshot{
		PlayerID:          s.PlayerID.String(),
		Pin:               s.Pin,
		EloBeforeSingles:  s.EloBeforeSingles,
		EloAfterSingles:   s.EloAfterSingles,
		EloBeforeDoubles:  s.EloBeforeDoubles,
		EloAfterDoubles:   s.EloAfterDoubles,
		Placement:         s.Placement,
		PlacementBonusElo: s.PlacementBonusElo,
	}
}

// GetSnapshotsByEvents returns the participant snapshots of several events,
// keyed by event ID.
func (r *EventRepository) GetSnapshotsByEvents(ctx context.Context, eventIDs []string) (map[string][]event.ParticipantSnapshot, error) {
	out := make(map[string][]event.ParticipantSnapshot, len(eventIDs))
	if len(eventIDs) == 0 {
		return out, nil
	}
	var rows []EventParticipantModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&rows).Where("event_id IN (?)", bun.List(eventIDs)).Scan(ctx); err != nil {
		return nil, err
	}
	for _, row := range rows {
		id := row.EventID.String()
		out[id] = append(out[id], snapshotToDomain(row))
	}
	return out, nil
}
