package player

import (
	"context"
	"log/slog"
	"slices"
	"sort"

	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/domain/tournament"

	"golang.org/x/sync/errgroup"
)

// PlayerEventStatsView pairs a child event (category) with the requested
// player's match record and Elo snapshot within it.
type PlayerEventStatsView struct {
	Event            *eventdomain.Event
	Stats            eventdomain.PlayerEventStats
	Matches          []eventdomain.PlayerMatchDetail
	Participated     bool // false if the player was registered but never actually played a match
	EloBeforeSingles *int16
	EloAfterSingles  *int16
	EloBeforeDoubles *int16
	EloAfterDoubles  *int16
	// PendingProposals previews the Elo effect of any not-yet-confirmed
	// score proposal on this player's matches within the event.
	PendingProposals []eventdomain.PendingProposalPreview
	// Placement/PlacementBonus are this player's durable podium result for
	// this specific event, if any -- see eventdomain.SavePlacementResults.
	Placement      *string
	PlacementBonus *float64
}

// PlayerTournamentView groups a player's per-event stats under the parent
// tournament they belong to.
type PlayerTournamentView struct {
	Tournament *tournament.Tournament
	Events     []PlayerEventStatsView
}

// TotalMatchesPlayed sums matches played across all events within this tournament.
func (v PlayerTournamentView) TotalMatchesPlayed() int {
	total := 0
	for _, ev := range v.Events {
		total += ev.Stats.Played
	}
	return total
}

type GetPlayerTournamentStatsUseCase struct {
	playerRepo     player.Repository
	eventRepo      eventdomain.Repository
	tournamentRepo tournament.Repository
}

func NewGetPlayerTournamentStatsUseCase(playerRepo player.Repository, eventRepo eventdomain.Repository, tournamentRepo tournament.Repository) *GetPlayerTournamentStatsUseCase {
	return &GetPlayerTournamentStatsUseCase{
		playerRepo:     playerRepo,
		eventRepo:      eventRepo,
		tournamentRepo: tournamentRepo,
	}
}

func (uc *GetPlayerTournamentStatsUseCase) Execute(ctx context.Context, playerID string) (*player.Player, []PlayerTournamentView, error) {
	var p *player.Player
	var events []*eventdomain.Event

	eg, egCtx := errgroup.WithContext(ctx)
	eg.Go(func() error {
		var err error
		p, err = uc.playerRepo.GetById(egCtx, playerID)
		return err
	})
	eg.Go(func() error {
		var err error
		events, err = uc.eventRepo.GetByParticipantID(egCtx, playerID)
		return err
	})
	if err := eg.Wait(); err != nil {
		return nil, nil, err
	}

	// One query for every event's Elo snapshots and one for the parent
	// tournaments, run together. Only the snapshots are best-effort.
	var eventIDs, tournamentIDs []string
	for _, ev := range events {
		eventIDs = append(eventIDs, ev.ID)
		if ev.TournamentID != nil && *ev.TournamentID != "" && !slices.Contains(tournamentIDs, *ev.TournamentID) {
			tournamentIDs = append(tournamentIDs, *ev.TournamentID)
		}
	}

	var snapshots map[string][]eventdomain.ParticipantSnapshot
	var parents []*tournament.Tournament
	eg2, eg2Ctx := errgroup.WithContext(ctx)
	// Snapshots only add the Elo columns: a failure is logged and the stats
	// still render. Without the parent headers there is nothing to group by,
	// so that failure is returned.
	eg2.Go(func() error {
		var err error
		if snapshots, err = uc.eventRepo.GetSnapshotsByEvents(eg2Ctx, eventIDs); err != nil {
			slog.Warn("player stats: loading Elo snapshots", "player", playerID, "err", err)
		}
		return nil
	})
	eg2.Go(func() (err error) { parents, err = uc.tournamentRepo.GetHeaders(eg2Ctx, tournamentIDs); return })
	if err := eg2.Wait(); err != nil {
		return nil, nil, err
	}

	snapshotsByEvent := make(map[string]eventdomain.ParticipantSnapshot, len(events))
	for eventID, rows := range snapshots {
		for _, snap := range rows {
			if snap.PlayerID == playerID {
				snapshotsByEvent[eventID] = snap
			}
		}
	}
	tournamentsByID := make(map[string]*tournament.Tournament, len(parents))
	for _, t := range parents {
		tournamentsByID[t.ID] = t
	}

	grouped := make(map[string][]PlayerEventStatsView)
	var order []string
	for _, ev := range events {
		if ev.TournamentID == nil || *ev.TournamentID == "" {
			continue
		}
		tid := *ev.TournamentID
		if _, ok := tournamentsByID[tid]; !ok {
			continue
		}
		if _, seen := grouped[tid]; !seen {
			order = append(order, tid)
		}

		stats := eventdomain.BuildPlayerEventStats(playerID, ev.Matches)
		view := PlayerEventStatsView{
			Event:            ev,
			Stats:            stats,
			Matches:          eventdomain.BuildPlayerMatchDetails(playerID, ev.Matches, ev.Status == eventdomain.StatusFinished),
			Participated:     stats.Played > 0,
			PendingProposals: eventdomain.BuildPendingProposalPreviews(playerID, ev.Name, ev.Matches),
		}
		if snap, ok := snapshotsByEvent[ev.ID]; ok {
			view.EloBeforeSingles = snap.EloBeforeSingles
			view.EloAfterSingles = snap.EloAfterSingles
			view.EloBeforeDoubles = snap.EloBeforeDoubles
			view.EloAfterDoubles = snap.EloAfterDoubles
			view.Placement = snap.Placement
			view.PlacementBonus = snap.PlacementBonusElo
		}
		grouped[tid] = append(grouped[tid], view)
	}

	sort.Slice(order, func(i, j int) bool {
		return tournamentsByID[order[i]].StartDate.After(tournamentsByID[order[j]].StartDate)
	})

	result := make([]PlayerTournamentView, 0, len(order))
	for _, tid := range order {
		result = append(result, PlayerTournamentView{
			Tournament: tournamentsByID[tid],
			Events:     grouped[tid],
		})
	}

	return p, result, nil
}
