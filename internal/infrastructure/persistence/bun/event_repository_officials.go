package bun

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/binary"
	"fmt"

	"table-tennis-backend/internal/domain/event"

	"github.com/google/uuid"
)

// generateUniqueTournamentPIN generates a 4-digit PIN (1000-9999) using crypto/rand,
// not already in usedPINs, then adds it to the set to prevent future collisions.
func generateUniqueTournamentPIN(usedPINs map[string]bool) string {
	var b [4]byte
	for {
		_, _ = cryptorand.Read(b[:])
		pinVal := int(binary.BigEndian.Uint32(b[:]))%9000 + 1000
		pin := fmt.Sprintf("%04d", pinVal)
		if !usedPINs[pin] {
			usedPINs[pin] = true
			return pin
		}
	}
}

// generateUniqueParticipantPIN draws PINs until one is free in the event. A
// failed lookup is returned: retrying it forever would pin a CPU core.
func (r *EventRepository) generateUniqueParticipantPIN(ctx context.Context, tournamentID uuid.UUID) (string, error) {
	for {
		var b [4]byte
		_, _ = cryptorand.Read(b[:])
		pinVal := int(binary.BigEndian.Uint32(b[:]))%9000 + 1000
		pin := fmt.Sprintf("%04d", pinVal)
		count, err := ExtractDB(ctx, r.db).NewSelect().
			Model((*EventParticipantModel)(nil)).
			Where("event_id = ? AND pin = ?", tournamentID, pin).
			Count(ctx)
		if err != nil {
			return "", fmt.Errorf("check participant PIN: %w", err)
		}
		if count == 0 {
			return pin, nil
		}
	}
}

// GetParticipantPIN returns the PIN for a specific player in a specific event.
func (r *EventRepository) GetParticipantPIN(ctx context.Context, tournamentID, playerID string) (string, error) {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return "", err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return "", err
	}
	var part EventParticipantModel
	err = ExtractDB(ctx, r.db).NewSelect().
		Model(&part).
		Where("event_id = ? AND player_id = ?", tID, pID).
		Scan(ctx)
	if err != nil {
		return "", err
	}
	return part.Pin, nil
}

// GetParticipantPINsByTournament returns a map of playerID -> PIN for all participants in a event.
func (r *EventRepository) GetParticipantPINsByTournament(ctx context.Context, tournamentID string) (map[string]string, error) {
	tID, err := uuid.Parse(tournamentID)
	if err != nil {
		return nil, err
	}
	var parts []EventParticipantModel
	err = ExtractDB(ctx, r.db).NewSelect().
		Model(&parts).
		Column("player_id", "pin").
		Where("event_id = ?", tID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[string]string, len(parts))
	for _, p := range parts {
		result[p.PlayerID.String()] = p.Pin
	}
	return result, nil
}

// resolveTournamentGroupID maps an event ID to the officials scope it belongs to:
// the parent tournament's ID, or the event's own ID when it has no parent.
func (r *EventRepository) resolveTournamentGroupID(ctx context.Context, eventID string) (uuid.UUID, error) {
	eID, err := uuid.Parse(eventID)
	if err != nil {
		return uuid.UUID{}, err
	}
	var groupID uuid.UUID
	err = ExtractDB(ctx, r.db).NewSelect().Table("events").ColumnExpr("COALESCE(tournament_id, id)").
		Where("id = ?", eID).Scan(ctx, &groupID)
	if err != nil {
		return uuid.UUID{}, err
	}
	return groupID, nil
}

// GetParticipantOrOfficialByPIN checks both event participants and tournament officials for a matching PIN.
func (r *EventRepository) GetParticipantOrOfficialByPIN(ctx context.Context, tournamentID string, pin string) (string, error) {
	if pin == "" {
		return "", fmt.Errorf("empty pin")
	}

	var playerID string

	// Check participants
	err := ExtractDB(ctx, r.db).NewSelect().Table("event_participants").Column("player_id").
		Where("event_id = ? AND pin = ?", tournamentID, pin).Scan(ctx, &playerID)
	if err == nil && playerID != "" {
		return playerID, nil
	}

	// Check officials, scoped to the whole tournament rather than this one event
	groupID, err := r.resolveTournamentGroupID(ctx, tournamentID)
	if err == nil {
		err = ExtractDB(ctx, r.db).NewSelect().Table("event_officials").Column("player_id").
			Where("tournament_id = ? AND pin = ?", groupID, pin).Scan(ctx, &playerID)
		if err == nil && playerID != "" {
			return playerID, nil
		}
	}

	return "", fmt.Errorf("no participant or official found with the given PIN")
}

func (r *EventRepository) AddOfficial(ctx context.Context, tournamentID string, playerID string, pin string) error {
	groupID, err := r.resolveTournamentGroupID(ctx, tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	official := &EventOfficialModel{
		TournamentID: groupID,
		PlayerID:     pID,
		Pin:          pin,
	}
	_, err = ExtractDB(ctx, r.db).NewInsert().Model(official).On("CONFLICT (tournament_id, player_id) DO UPDATE").Set("pin = EXCLUDED.pin").Exec(ctx)
	return err
}

func (r *EventRepository) RemoveOfficial(ctx context.Context, tournamentID string, playerID string) error {
	groupID, err := r.resolveTournamentGroupID(ctx, tournamentID)
	if err != nil {
		return err
	}
	pID, err := uuid.Parse(playerID)
	if err != nil {
		return err
	}
	_, err = ExtractDB(ctx, r.db).NewDelete().Model((*EventOfficialModel)(nil)).Where("tournament_id = ? AND player_id = ?", groupID, pID).Exec(ctx)
	return err
}

func (r *EventRepository) GetOfficials(ctx context.Context, tournamentID string) ([]event.ParticipantSnapshot, error) {
	groupID, err := r.resolveTournamentGroupID(ctx, tournamentID)
	if err != nil {
		return nil, err
	}
	var officials []EventOfficialModel
	if err := ExtractDB(ctx, r.db).NewSelect().Model(&officials).Where("tournament_id = ?", groupID).Scan(ctx); err != nil {
		return nil, err
	}
	var snapshots []event.ParticipantSnapshot
	for _, o := range officials {
		snapshots = append(snapshots, event.ParticipantSnapshot{
			PlayerID: o.PlayerID.String(),
			Pin:      o.Pin,
		})
	}
	return snapshots, nil
}
