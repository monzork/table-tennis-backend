package event

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/application/leaderboard"
	"table-tennis-backend/internal/domain/bracket"
	divisionDomain "table-tennis-backend/internal/domain/division"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"golang.org/x/sync/errgroup"
)

type PublicEventDetailView struct {
	Event            *eventdomain.Event
	Divisions        []*divisionDomain.Division
	BracketViewModel *bracket.Bracket
	RefereeNames     map[string]string
	JSONLD           string
	ParticipantRows  []ParticipantRow
}

type GetPublicEventDetailViewUseCase struct {
	getByID         *GetEventByIDUseCase
	leaderboardUC   *leaderboard.GetLeaderboardUseCase
	divisionUC      *division.DivisionUseCase
	buildBoardCards func(*eventdomain.Event, []*divisionDomain.Division) ([]BoardCard, []BoardCard, []BoardCard) // We'll inject or use a domain service for BoardCards if needed, wait.
}

func NewGetPublicEventDetailViewUseCase(getByID *GetEventByIDUseCase, leaderboardUC *leaderboard.GetLeaderboardUseCase, divisionUC *division.DivisionUseCase) *GetPublicEventDetailViewUseCase {
	return &GetPublicEventDetailViewUseCase{
		getByID:       getByID,
		leaderboardUC: leaderboardUC,
		divisionUC:    divisionUC,
	}
}

// Execute performs the complex orchestration and view-model construction.
func (uc *GetPublicEventDetailViewUseCase) Execute(ctx context.Context, eventID string, statusFilter, playerSearch string, canonicalURL string, buildBoardCards func(*eventdomain.Event, []*divisionDomain.Division) ([]BoardCard, []BoardCard, []BoardCard), tmap map[string]string) (*PublicEventDetailView, error) {
	var (
		t         *eventdomain.Event
		divisions []*divisionDomain.Division
	)
	eg, egCtx := errgroup.WithContext(ctx)
	eg.Go(func() (err error) { t, err = uc.getByID.Execute(egCtx, eventID); return })
	eg.Go(func() (err error) { divisions, err = uc.divisionUC.GetAll(egCtx); return })
	if err := eg.Wait(); err != nil {
		return nil, err
	}

	playerSearch = strings.ToLower(playerSearch)

	// 1. Generate virtual scheduled matches and append to allMatches
	allMatches := t.Matches
	scheduledCards, _, _ := buildBoardCards(t, divisions)

	queuePosMap := make(map[string]int)
	for i, sc := range scheduledCards {
		key := sc.MatchID
		if key == "" {
			key = fmt.Sprintf("virtual_%s_%s", sc.P1Id, sc.P2Id)
		}
		queuePosMap[key] = i + 1
	}

	for i := range allMatches {
		if allMatches[i].ID != "" {
			if pos, ok := queuePosMap[allMatches[i].ID]; ok {
				allMatches[i].QueuePosition = pos
			}
		}
	}

	for _, sc := range scheduledCards {
		if sc.MatchID == "" {
			var teamA, teamB []*player.Player

			if t.Type == "teams" || t.Type == "doubles" || t.Type == "mixed_doubles" {
				for _, tm := range t.Teams {
					if tm.ID == sc.P1Id {
						avgElo := tm.AverageElo(t.Type)
						teamA = append(teamA, &player.Player{
							ID: tm.ID, FirstName: tm.Name, LastName: " (Team)", SinglesElo: avgElo, DoublesElo: avgElo,
						})
					}
					if tm.ID == sc.P2Id {
						avgElo := tm.AverageElo(t.Type)
						teamB = append(teamB, &player.Player{
							ID: tm.ID, FirstName: tm.Name, LastName: " (Team)", SinglesElo: avgElo, DoublesElo: avgElo,
						})
					}
				}
			} else {
				for _, p := range t.Participants {
					if p.ID == sc.P1Id {
						teamA = append(teamA, p)
					}
					if p.ID == sc.P2Id {
						teamB = append(teamB, p)
					}
				}
			}

			if len(teamA) > 0 && len(teamB) > 0 {
				allMatches = append(allMatches, eventdomain.Match{
					ID:            "",
					EventID:       t.ID,
					MatchType:     t.Type,
					TeamA:         teamA,
					TeamB:         teamB,
					Status:        eventdomain.StatusScheduled,
					Stage:         sc.Stage,
					QueuePosition: queuePosMap[fmt.Sprintf("virtual_%s_%s", sc.P1Id, sc.P2Id)],
				})
			}
		}
	}

	// 2. Build the BracketViewModel using ALL matches
	tForVM := *t
	tForVM.Matches = allMatches
	vm := bracket.BuildBracket(&tForVM, divisions, tmap)
	vm.IsPublic = true

	// 3. Filter matches for the list view below the bracket
	var displayMatches []eventdomain.Match
	for _, m := range allMatches {
		matchStatus := statusFilter == "all" || string(m.Status) == statusFilter
		matchPlayer := true

		if playerSearch != "" {
			searchTerms := strings.Fields(playerSearch)
			var names []string
			for _, p := range m.TeamA {
				names = append(names, strings.ToLower(fmt.Sprintf("%s %s %s %s", p.FirstName, p.SecondName, p.LastName, p.SecondLastName)))
			}
			for _, p := range m.TeamB {
				names = append(names, strings.ToLower(fmt.Sprintf("%s %s %s %s", p.FirstName, p.SecondName, p.LastName, p.SecondLastName)))
			}
			fullMatchString := strings.Join(names, " ")

			matchPlayer = true
			for _, term := range searchTerms {
				if !strings.Contains(fullMatchString, term) {
					matchPlayer = false
					break
				}
			}
		}

		if matchStatus && matchPlayer {
			displayMatches = append(displayMatches, m)
		}
	}
	t.Matches = displayMatches

	// 4. Build a map of Referee IDs to Names
	refereeNames := make(map[string]string)
	var refereeIDs []string
	for _, m := range t.Matches {
		if m.RefereeID != nil && !slices.Contains(refereeIDs, *m.RefereeID) {
			refereeIDs = append(refereeIDs, *m.RefereeID)
		}
	}
	referees, _ := uc.leaderboardUC.Players(ctx, refereeIDs) // names are best-effort
	for _, p := range referees {
		refereeNames[p.ID] = p.FirstNameWithSecond() + " " + p.LastNameWithSecond()
	}

	// 5. SEO additions
	jsonLD := buildEventJSONLD(t.Name, t.StartDate, t.EndDate, canonicalURL)

	rows := BuildParticipantRows(t, divisions, nil)

	return &PublicEventDetailView{
		Event:            t,
		Divisions:        divisions,
		BracketViewModel: vm,
		RefereeNames:     refereeNames,
		JSONLD:           jsonLD,
		ParticipantRows:  rows,
	}, nil
}

// buildEventJSONLD is the schema.org description of the event, marshalled so
// quotes and backslashes in the name are escaped, and < > & become \u003c etc.
// (json.Marshal's default), so a name cannot close the surrounding <script>.
func buildEventJSONLD(name string, start, end time.Time, url string) string {
	type place struct {
		Type string `json:"@type"`
		Name string `json:"name"`
	}
	doc := struct {
		Context   string `json:"@context"`
		Type      string `json:"@type"`
		Name      string `json:"name"`
		StartDate string `json:"startDate"`
		EndDate   string `json:"endDate"`
		Sport     string `json:"sport"`
		URL       string `json:"url"`
		Location  place  `json:"location"`
	}{"https://schema.org", "SportsEvent", name, start.Format(time.RFC3339), end.Format(time.RFC3339),
		"Table Tennis", url, place{"Place", "Nicaragua"}}
	b, err := json.Marshal(doc)
	if err != nil {
		return ""
	}
	return string(b)
}
