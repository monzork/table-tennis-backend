package event

import (
	"context"
	"log/slog"
	"sort"
	"strings"

	"table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/application/leaderboard"
	"table-tennis-backend/internal/domain/bracket"
	divisionDomain "table-tennis-backend/internal/domain/division"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"golang.org/x/sync/errgroup"
)

type EventDetailView struct {
	Event                 *eventdomain.Event
	Players               any
	Divisions             []*divisionDomain.Division
	BracketViewModel      *bracket.Bracket
	AvailableParticipants []*player.Player
	ParticipantRows       []ParticipantRow
	Officials             []eventdomain.ParticipantSnapshot
	PlayerPins            map[string]string
}

type ParticipantRow struct {
	Player    *player.Player
	Seed      int
	GroupName string
	DivName   string
	Pin       string
	Elo       int16
}

type GetEventDetailViewUseCase struct {
	getByID       *GetEventByIDUseCase
	leaderboardUC *leaderboard.GetLeaderboardUseCase
	divisionUC    *division.DivisionUseCase
}

func NewGetEventDetailViewUseCase(getByID *GetEventByIDUseCase, leaderboardUC *leaderboard.GetLeaderboardUseCase, divisionUC *division.DivisionUseCase) *GetEventDetailViewUseCase {
	return &GetEventDetailViewUseCase{
		getByID:       getByID,
		leaderboardUC: leaderboardUC,
		divisionUC:    divisionUC,
	}
}

func (uc *GetEventDetailViewUseCase) Execute(ctx context.Context, tournamentID string, statusFilter, playerSearch string, tmap map[string]string) (*EventDetailView, error) {
	var (
		t         *eventdomain.Event
		divisions []*divisionDomain.Division
		snapshots []eventdomain.ParticipantSnapshot
		officials []eventdomain.ParticipantSnapshot
	)
	eg, egCtx := errgroup.WithContext(ctx)
	eg.Go(func() (err error) { t, err = uc.getByID.Execute(egCtx, tournamentID); return })
	eg.Go(func() (err error) { divisions, err = uc.divisionUC.GetAll(egCtx); return })
	// Snapshots and officials only decorate the page: a failure is logged and
	// the page renders without them.
	eg.Go(func() error {
		var err error
		if snapshots, err = uc.getByID.GetSnapshots(egCtx, tournamentID); err != nil {
			slog.Warn("event detail: loading participant snapshots", "event", tournamentID, "err", err)
		}
		return nil
	})
	eg.Go(func() error {
		var err error
		if officials, err = uc.getByID.GetOfficials(egCtx, tournamentID); err != nil {
			slog.Warn("event detail: loading officials", "event", tournamentID, "err", err)
		}
		return nil
	})
	if err := eg.Wait(); err != nil {
		return nil, err
	}

	playerSearch = strings.ToLower(playerSearch)

	if statusFilter != "all" || playerSearch != "" {
		var filtered []eventdomain.Match
		for _, m := range t.Matches {
			matchStatus := statusFilter == "all" || string(m.Status) == statusFilter
			matchPlayer := true

			if playerSearch != "" {
				matchPlayer = false
				for _, p := range m.TeamA {
					if strings.Contains(strings.ToLower(p.FirstName), playerSearch) || strings.Contains(strings.ToLower(p.LastName), playerSearch) {
						matchPlayer = true
						break
					}
				}
				if !matchPlayer {
					for _, p := range m.TeamB {
						if strings.Contains(strings.ToLower(p.FirstName), playerSearch) || strings.Contains(strings.ToLower(p.LastName), playerSearch) {
							matchPlayer = true
							break
						}
					}
				}
			}

			if matchStatus && matchPlayer {
				filtered = append(filtered, m)
			}
		}
		t.Matches = filtered
	}

	vm := bracket.BuildBracket(t, divisions, tmap)

	var availableParticipants []*player.Player
	assignedMap := make(map[string]bool)
	for _, team := range t.Teams {
		for _, p := range team.Players {
			assignedMap[p.ID] = true
		}
	}
	for _, p := range t.Participants {
		if !assignedMap[p.ID] {
			availableParticipants = append(availableParticipants, p)
		}
	}

	playerPins := make(map[string]string)
	for _, snap := range snapshots {
		playerPins[snap.PlayerID] = snap.Pin
	}

	rows := BuildParticipantRows(t, divisions, playerPins)

	officialIDs := make([]string, len(officials))
	for i, o := range officials {
		officialIDs[i] = o.PlayerID
	}
	officialPlayers, _ := uc.leaderboardUC.Players(ctx, officialIDs)

	return &EventDetailView{
		Event:                 t,
		Players:               officialPlayers,
		Divisions:             divisions,
		BracketViewModel:      vm,
		AvailableParticipants: availableParticipants,
		ParticipantRows:       rows,
		Officials:             officials,
		PlayerPins:            playerPins,
	}, nil
}

// BuildParticipantRows computes the seed/group/division/Elo breakdown for
// every participant of an event, shared by the admin and public event-detail
// view models. playerPins may be nil (the public view never surfaces PINs).
func BuildParticipantRows(t *eventdomain.Event, divisions []*divisionDomain.Division, playerPins map[string]string) []ParticipantRow {
	playerGroupMap := make(map[string]string)
	for _, g := range t.Groups {
		gDisplayName := g.Name
		if idx := strings.Index(g.Name, " - "); idx != -1 {
			gDisplayName = g.Name[idx+3:]
		}
		for _, p := range g.Players {
			playerGroupMap[p.ID] = gDisplayName
		}
	}

	playerDivMap := make(map[string]string)
	for _, p := range t.Participants {
		elo := p.DivisionElo()
		if t.Type == "doubles" || t.Type == "mixed_doubles" {
			elo = p.DoublesElo
		}
		if d := divisionDomain.FirstForEvent(divisions, t.Type, elo); d != nil {
			playerDivMap[p.ID] = d.Name
		} else if !t.SkipElo {
			playerDivMap[p.ID] = "Open Bracket"
		}
	}

	sortedParts := make([]*player.Player, len(t.Participants))
	copy(sortedParts, t.Participants)
	sort.Slice(sortedParts, func(i, j int) bool {
		if t.Type == "doubles" || t.Type == "mixed_doubles" {
			return sortedParts[i].DoublesElo > sortedParts[j].DoublesElo
		}
		return sortedParts[i].SinglesElo > sortedParts[j].SinglesElo
	})
	seedMap := make(map[string]int, len(sortedParts))
	for i, p := range sortedParts {
		seedMap[p.ID] = i + 1
	}

	rows := make([]ParticipantRow, len(sortedParts))
	for i, p := range sortedParts {
		elo := p.SinglesElo
		if t.Type == "doubles" || t.Type == "mixed_doubles" {
			elo = p.DoublesElo
		}
		rows[i] = ParticipantRow{
			Player:    p,
			Seed:      seedMap[p.ID],
			GroupName: playerGroupMap[p.ID],
			DivName:   playerDivMap[p.ID],
			Pin:       playerPins[p.ID],
			Elo:       elo,
		}
	}
	return rows
}
