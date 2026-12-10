package match_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"table-tennis-backend/internal/application/match"
	divisionDomain "table-tennis-backend/internal/domain/division"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentdomain "table-tennis-backend/internal/domain/tournament"
	"table-tennis-backend/internal/infrastructure/identity"
)

func init() {
	idgen.Register(identity.NewUUIDGenerator())
}

// ── Mocks ──────────────────────────────────────────────────────────────────

type mockMatchRepo struct {
	matches          map[string]*eventdomain.Match
	subMatches       map[string][]*eventdomain.Match
	occupiedTables   map[int]bool
	scoresUpdated    bool
	subCreated       bool
	squadsUpdated    bool
	lastAssignments  []eventdomain.SubMatchSquadAssignment
	saveErr          error
	getAllErr        error
	getSubMatchesErr error
	findOrCreateID   string
	findOrCreateErr  error
	onGetByID        func(*eventdomain.Match)
}

func newMockMatchRepo() *mockMatchRepo {
	return &mockMatchRepo{
		matches:        make(map[string]*eventdomain.Match),
		subMatches:     make(map[string][]*eventdomain.Match),
		occupiedTables: make(map[int]bool),
	}
}

func (m *mockMatchRepo) Save(ctx context.Context, match *eventdomain.Match) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.matches[match.ID] = match
	return nil
}
func (m *mockMatchRepo) CountUnfinishedMatches(ctx context.Context, tournamentID string) (int, error) {
	return 0, nil
}
func (m *mockMatchRepo) GroupStageFinished(ctx context.Context, eventID string) (bool, error) {
	return false, nil
}
func (m *mockMatchRepo) CountFinishedMatches(ctx context.Context, tournamentID string) (int, error) {
	return 0, nil
}
func (m *mockMatchRepo) GetAll(ctx context.Context) ([]*eventdomain.Match, error) {
	if m.getAllErr != nil {
		return nil, m.getAllErr
	}
	var res []*eventdomain.Match
	for _, match := range m.matches {
		res = append(res, match)
	}
	return res, nil
}
func (m *mockMatchRepo) GetByID(ctx context.Context, id string) (*eventdomain.Match, error) {
	match, ok := m.matches[id]
	if !ok {
		return nil, errors.New("match not found")
	}
	if m.onGetByID != nil {
		m.onGetByID(match)
	}
	cp := *match // a real repository returns a fresh copy on every read
	return &cp, nil
}
func (m *mockMatchRepo) GetSubMatches(ctx context.Context, parentMatchID string) ([]*eventdomain.Match, error) {
	if m.getSubMatchesErr != nil {
		return nil, m.getSubMatchesErr
	}
	return m.subMatches[parentMatchID], nil
}
func (m *mockMatchRepo) GetMatchByParticipants(ctx context.Context, tournamentID, p1ID, p2ID, stage string) (*eventdomain.Match, error) {
	for _, x := range m.matches {
		if x.EventID == tournamentID && x.Stage == stage && len(x.TeamA) > 0 && len(x.TeamB) > 0 &&
			((x.TeamA[0].ID == p1ID && x.TeamB[0].ID == p2ID) || (x.TeamA[0].ID == p2ID && x.TeamB[0].ID == p1ID)) {
			return x, nil
		}
	}
	return nil, nil
}
func (m *mockMatchRepo) UpdateScore(ctx context.Context, id string, sets []eventdomain.MatchSet, stageRule eventdomain.StageRule, isForfeit bool) error {
	m.scoresUpdated = true
	if match, ok := m.matches[id]; ok {
		match.Sets = sets
		match.IsForfeit = isForfeit
	}
	return nil
}
func (m *mockMatchRepo) DoubleForfeit(ctx context.Context, id string) error {
	if match, ok := m.matches[id]; ok {
		match.Status = "double_forfeit"
		match.WinnerTeam = ""
	}
	return nil
}
func (m *mockMatchRepo) ProposeScore(ctx context.Context, matchID string, sets []eventdomain.MatchSet, proposedByPlayerID string, stageRule eventdomain.StageRule) error {
	if match, ok := m.matches[matchID]; ok {
		match.ProposedSets = sets
		match.ProposedByPlayerID = &proposedByPlayerID
		now := time.Now()
		match.ProposedAt = &now
	}
	return nil
}
func (m *mockMatchRepo) ClearScoreProposal(ctx context.Context, matchID string) error {
	if match, ok := m.matches[matchID]; ok {
		match.ProposedSets = nil
		match.ProposedByPlayerID = nil
		match.ProposedAt = nil
	}
	return nil
}
func (m *mockMatchRepo) GetOccupiedTablesByEvent(ctx context.Context, eventID string) ([]int, error) {
	var res []int
	for tNum, occupied := range m.occupiedTables {
		if occupied {
			res = append(res, tNum)
		}
	}
	return res, nil
}
func (m *mockMatchRepo) GetOccupiedTablesByTournament(ctx context.Context, tournamentID string) ([]int, error) {
	return m.GetOccupiedTablesByEvent(ctx, tournamentID)
}
func (m *mockMatchRepo) IsTableOccupiedByOtherMatch(ctx context.Context, matchID string, tableNumber int) (bool, error) {
	return m.occupiedTables[tableNumber], nil
}
func (m *mockMatchRepo) UpdateMetadata(ctx context.Context, matchID string, refereeID *string, tableNumber *int) error {
	if match, ok := m.matches[matchID]; ok {
		match.TableNumber = tableNumber
	}
	return nil
}
func (m *mockMatchRepo) ResetMatch(ctx context.Context, matchID string) error {
	return nil
}
func (m *mockMatchRepo) GetInProgressMatchOnTable(ctx context.Context, tableNumber int, tournamentID, eventID string) (*eventdomain.Match, error) {
	return nil, nil
}
func (m *mockMatchRepo) HasStartedOrFinishedMatches(ctx context.Context, tournamentID string) (bool, error) {
	return false, nil
}
func (m *mockMatchRepo) DeleteMatches(ctx context.Context, ids []string) error { return nil }

func (m *mockMatchRepo) DeleteByEvent(ctx context.Context, tournamentID string) error {
	return nil
}
func (m *mockMatchRepo) FinishMatch(ctx context.Context, cmd eventdomain.FinishMatchCommand) error {
	return nil
}
func (m *mockMatchRepo) UpdateEloDeltas(ctx context.Context, updates []eventdomain.EloDeltaUpdate) error {
	return nil
}
func (m *mockMatchRepo) FindOrCreateMatch(ctx context.Context, tournamentID, p1ID, p2ID, stage, matchType string) (string, error) {
	if m.findOrCreateErr != nil {
		return "", m.findOrCreateErr
	}
	return m.findOrCreateID, nil
}
func (m *mockMatchRepo) CreateSubMatches(ctx context.Context, cmd eventdomain.CreateSubMatchesCommand) error {
	m.subCreated = true
	return nil
}
func (m *mockMatchRepo) UpdateSubMatchSquads(ctx context.Context, cmd eventdomain.UpdateSubMatchSquadsCommand) error {
	m.squadsUpdated = true
	m.lastAssignments = cmd.Assignments
	return nil
}

type mockEventRepo struct {
	officials    []eventdomain.ParticipantSnapshot
	officialsErr error
	events       map[string]*eventdomain.Event
}

func newMockEventRepo() *mockEventRepo {
	return &mockEventRepo{
		events: make(map[string]*eventdomain.Event),
	}
}

func (m *mockEventRepo) Save(ctx context.Context, t *eventdomain.Event) error {
	m.events[t.ID] = t
	return nil
}
func (m *mockEventRepo) Update(ctx context.Context, t *eventdomain.Event) error {
	m.events[t.ID] = t
	return nil
}
func (m *mockEventRepo) GetByID(ctx context.Context, id string) (*eventdomain.Event, error) {
	e, ok := m.events[id]
	if !ok {
		return nil, errors.New("event not found")
	}
	return e, nil
}
func (m *mockEventRepo) GetMeta(ctx context.Context, id string) (*eventdomain.Event, error) {
	return m.GetByID(ctx, id)
}

func (m *mockEventRepo) GetByIDLite(ctx context.Context, id string) (*eventdomain.Event, error) {
	return m.GetByID(ctx, id)
}
func (m *mockEventRepo) GetAll(ctx context.Context) ([]*eventdomain.Event, error) { return nil, nil }
func (m *mockEventRepo) UpdateEventIDBulk(ctx context.Context, tournamentIDs []string, eventID string) error {
	return nil
}
func (m *mockEventRepo) UpdateGroups(ctx context.Context, t *eventdomain.Event) error { return nil }
func (m *mockEventRepo) Delete(ctx context.Context, id string) error                  { return nil }
func (m *mockEventRepo) UpdateParticipantElo(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	return nil
}
func (m *mockEventRepo) UpdateParticipantsElo(ctx context.Context, tournamentID string, ageCategory string, players []*playerDomain.Player) error {
	return nil
}
func (m *mockEventRepo) UpdateParticipantEloBefore(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	return nil
}
func (m *mockEventRepo) AddParticipant(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	return nil
}
func (m *mockEventRepo) RemoveParticipant(ctx context.Context, tournamentID string, playerID string) error {
	return nil
}
func (m *mockEventRepo) SaveTeam(ctx context.Context, team *eventdomain.Team) error { return nil }
func (m *mockEventRepo) DeleteTeam(ctx context.Context, id string) error            { return nil }
func (m *mockEventRepo) AddPlayerToTeam(ctx context.Context, teamID string, playerID string) error {
	return nil
}
func (m *mockEventRepo) RemovePlayerFromTeam(ctx context.Context, teamID string, playerID string) error {
	return nil
}
func (m *mockEventRepo) GetParticipantSnapshots(ctx context.Context, tournamentID string) ([]eventdomain.ParticipantSnapshot, error) {
	return nil, nil
}
func (m *mockEventRepo) GetPreviousEloSnapshots(ctx context.Context, rankType string, ageCategory string) (map[string]int16, error) {
	return nil, nil
}

func (m *mockEventRepo) SavePlacementResults(ctx context.Context, eventID string, results map[string]eventdomain.PlacementDetail) error {
	return nil
}

func (m *mockEventRepo) GetPlacementHistoryByPlayerID(ctx context.Context, playerID string) ([]eventdomain.PlacementRecord, error) {
	return nil, nil
}
func (m *mockEventRepo) GetParticipantOrOfficialByPIN(ctx context.Context, tournamentID string, pin string) (string, error) {
	return "", nil
}
func (m *mockEventRepo) AddOfficial(ctx context.Context, tournamentID string, playerID string, pin string) error {
	return nil
}
func (m *mockEventRepo) RemoveOfficial(ctx context.Context, tournamentID string, playerID string) error {
	return nil
}
func (m *mockEventRepo) GetOfficials(ctx context.Context, tournamentID string) ([]eventdomain.ParticipantSnapshot, error) {
	return m.officials, m.officialsErr
}
func (m *mockEventRepo) GetTournamentNumTables(ctx context.Context, eventID string) (int, error) {
	return 4, nil
}
func (m *mockEventRepo) GetByParticipantID(ctx context.Context, playerID string) ([]*eventdomain.Event, error) {
	return nil, nil
}

type mockGrandRepo struct {
	grands map[string]*tournamentdomain.Tournament
}

func newMockGrandRepo() *mockGrandRepo {
	return &mockGrandRepo{
		grands: make(map[string]*tournamentdomain.Tournament),
	}
}

func (m *mockGrandRepo) Save(ctx context.Context, e *tournamentdomain.Tournament) error {
	m.grands[e.ID] = e
	return nil
}
func (m *mockGrandRepo) Update(ctx context.Context, e *tournamentdomain.Tournament) error {
	m.grands[e.ID] = e
	return nil
}
func (m *mockGrandRepo) GetByID(ctx context.Context, id string) (*tournamentdomain.Tournament, error) {
	g, ok := m.grands[id]
	if !ok {
		return nil, errors.New("grand tournament not found")
	}
	return g, nil
}
func (m *mockGrandRepo) GetByIDDeep(ctx context.Context, id string) (*tournamentdomain.Tournament, error) {
	return m.GetByID(ctx, id)
}
func (m *mockGrandRepo) GetAll(ctx context.Context) ([]*tournamentdomain.Tournament, error) {
	return nil, nil
}
func (m *mockGrandRepo) Delete(ctx context.Context, id string) error          { return nil }
func (m *mockGrandRepo) DeleteEvents(ctx context.Context, ids []string) error { return nil }

type mockPlayerRepo struct {
	players map[string]*playerDomain.Player
}

func newMockPlayerRepo() *mockPlayerRepo {
	return &mockPlayerRepo{
		players: make(map[string]*playerDomain.Player),
	}
}

func (m *mockPlayerRepo) GetById(ctx context.Context, id string) (*playerDomain.Player, error) {
	p, ok := m.players[id]
	if !ok {
		return nil, errors.New("player not found")
	}
	return p, nil
}
func (m *mockPlayerRepo) GetByIDs(ctx context.Context, ids []string) ([]*playerDomain.Player, error) {
	var res []*playerDomain.Player
	for _, id := range ids {
		if id == "error_id" {
			return nil, errors.New("forced error")
		}
		if p, ok := m.players[id]; ok {
			res = append(res, p)
		}
	}
	return res, nil
}
func (m *mockPlayerRepo) Save(ctx context.Context, p *playerDomain.Player) error { return nil }
func (m *mockPlayerRepo) SaveMultiple(ctx context.Context, players []*playerDomain.Player) error {
	return nil
}
func (m *mockPlayerRepo) UpdateElo(ctx context.Context, players []*playerDomain.Player) error {
	return nil
}
func (m *mockPlayerRepo) UpdateEloForCategory(ctx context.Context, ageCategory string, players []*playerDomain.Player) error {
	return nil
}
func (m *mockPlayerRepo) UpdateInactivity(ctx context.Context, players []*playerDomain.Player) error {
	return nil
}
func (m *mockPlayerRepo) Delete(ctx context.Context, id string) error { return nil }
func (m *mockPlayerRepo) Search(ctx context.Context, query string) ([]*playerDomain.Player, error) {
	return nil, nil
}
func (m *mockPlayerRepo) SearchForSelection(ctx context.Context, query, gender string) ([]*playerDomain.Player, error) {
	return nil, nil
}
func (m *mockPlayerRepo) GetAll(ctx context.Context) ([]*playerDomain.Player, error) { return nil, nil }
func (m *mockPlayerRepo) GetAllSingles(ctx context.Context) ([]*playerDomain.Player, error) {
	return nil, nil
}
func (m *mockPlayerRepo) GetAllDoubles(ctx context.Context) ([]*playerDomain.Player, error) {
	return nil, nil
}
func (m *mockPlayerRepo) GetByGuardianAccountID(ctx context.Context, accountID string) ([]*playerDomain.Player, error) {
	return nil, nil
}

type mockDivisionRepo struct {
	divisions map[string]*divisionDomain.Division
}

func newMockDivisionRepo() *mockDivisionRepo {
	return &mockDivisionRepo{
		divisions: make(map[string]*divisionDomain.Division),
	}
}

func (m *mockDivisionRepo) GetById(ctx context.Context, id string) (*divisionDomain.Division, error) {
	d, ok := m.divisions[id]
	if !ok {
		return nil, errors.New("division not found")
	}
	return d, nil
}
func (m *mockDivisionRepo) GetAll(ctx context.Context) ([]*divisionDomain.Division, error) {
	if _, ok := m.divisions["error_id"]; ok {
		return nil, errors.New("forced error")
	}
	var res []*divisionDomain.Division
	for _, d := range m.divisions {
		res = append(res, d)
	}
	return res, nil
}
func (m *mockDivisionRepo) Save(ctx context.Context, d *divisionDomain.Division) error { return nil }
func (m *mockDivisionRepo) Delete(ctx context.Context, id string) error                { return nil }

// ── Tests ──────────────────────────────────────────────────────────────────

func TestCreateMatchUseCase(t *testing.T) {
	matchRepo := newMockMatchRepo()
	eventRepo := newMockEventRepo()
	playerRepo := newMockPlayerRepo()
	divisionRepo := newMockDivisionRepo()

	now := time.Now()
	e, _ := eventdomain.NewEvent("e1", "Singles Event", "singles", "single_elimination", "men", "", now, now.Add(24*time.Hour), nil, 2, nil, false)
	_ = eventRepo.Save(context.Background(), e)

	p1, _ := playerDomain.NewPlayer("p1", "Player", "One", now, "M", "USA", "", "1")
	p2, _ := playerDomain.NewPlayer("p2", "Player", "Two", now, "M", "USA", "", "2")
	playerRepo.players["p1"] = p1
	playerRepo.players["p2"] = p2

	uc := match.NewCreateMatchUseCase(matchRepo, playerRepo, eventRepo, divisionRepo)
	ctx := context.Background()

	t.Run("successful create singles match", func(t *testing.T) {
		m, err := uc.Execute(ctx, "e1", "singles", []string{"p1"}, []string{"p2"}, "quarter_final")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.EventID != "e1" || m.Stage != "quarter_final" {
			t.Errorf("unexpected match fields: %+v", m)
		}
		if len(m.TeamA) != 1 || m.TeamA[0].ID != "p1" {
			t.Errorf("unexpected team A: %v", m.TeamA)
		}
	})

	t.Run("event not found", func(t *testing.T) {
		_, err := uc.Execute(ctx, "nonexistent", "singles", []string{"p1"}, []string{"p2"})
		if err == nil {
			t.Fatal("expected error for nonexistent event")
		}
	})

	t.Run("team A player not found", func(t *testing.T) {
		_, err := uc.Execute(ctx, "e1", "singles", []string{"error_id"}, []string{"p2"})
		if err == nil {
			t.Fatal("expected error for team A player not found")
		}
	})

	t.Run("team B player not found", func(t *testing.T) {
		_, err := uc.Execute(ctx, "e1", "singles", []string{"p1"}, []string{"error_id"})
		if err == nil {
			t.Fatal("expected error for team B player not found")
		}
	})

	t.Run("doubles with valid teams", func(t *testing.T) {
		eTeams, _ := eventdomain.NewEvent("e_teams", "Teams Event", "doubles", "single_elimination", "men", "", now, now.Add(24*time.Hour), nil, 2, nil, false)
		eTeams.Teams = []*eventdomain.Team{
			{ID: "t1", Players: []*playerDomain.Player{p1}},
			{ID: "t2", Players: []*playerDomain.Player{p2}},
		}
		_ = eventRepo.Save(ctx, eTeams)

		maxElo := int16(1500)
		div1, _ := divisionDomain.NewDivision("d1", "Div 1", 1, 0, &maxElo, "both", "#ffffff")
		divisionRepo.divisions["d1"] = div1

		m, err := uc.Execute(ctx, "e_teams", "doubles", []string{"t1"}, []string{"t2"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.DivisionID != "d1" {
			t.Errorf("expected division d1, got %s", m.DivisionID)
		}
	})

	t.Run("team A not found in event", func(t *testing.T) {
		_, err := uc.Execute(ctx, "e1", "doubles", []string{"invalid"}, []string{"t2"})
		if err == nil {
			t.Fatal("expected error for team A not found")
		}
	})

	t.Run("team B not found in event", func(t *testing.T) {
		eTeams2, _ := eventdomain.NewEvent("e_teams2", "Teams Event", "doubles", "single_elimination", "men", "", now, now.Add(24*time.Hour), nil, 2, nil, false)
		eTeams2.Teams = []*eventdomain.Team{
			{ID: "t1", Players: []*playerDomain.Player{p1}},
		}
		_ = eventRepo.Save(ctx, eTeams2)
		_, err := uc.Execute(ctx, "e_teams2", "doubles", []string{"t1"}, []string{"invalid"})
		if err == nil {
			t.Fatal("expected error for team B not found")
		}
	})

	t.Run("empty match type defaults to singles", func(t *testing.T) {
		m, err := uc.Execute(ctx, "e1", "", []string{"p1"}, []string{"p2"}, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.MatchType != "singles" || m.Stage != "group" {
			t.Errorf("unexpected match type %s or stage %s", m.MatchType, m.Stage)
		}
	})

	t.Run("determinePlayerDivision GetAll error yields empty division", func(t *testing.T) {
		eDivErr, _ := eventdomain.NewEvent("e_div_err", "Div Err Event", "singles", "single_elimination", "men", "", now, now.Add(24*time.Hour), nil, 2, nil, false)
		_ = eventRepo.Save(ctx, eDivErr)

		errDivRepo := newMockDivisionRepo()
		errDivRepo.divisions["error_id"] = div1ForErrTest()
		ucErr := match.NewCreateMatchUseCase(matchRepo, playerRepo, eventRepo, errDivRepo)

		m, err := ucErr.Execute(ctx, "e_div_err", "singles", []string{"p1"}, []string{"p2"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.DivisionID != "" {
			t.Errorf("expected empty division on GetAll error, got %s", m.DivisionID)
		}
	})

	t.Run("determinePlayerDivision no matching range yields empty division", func(t *testing.T) {
		eNoMatch, _ := eventdomain.NewEvent("e_no_match", "No Match Event", "singles", "single_elimination", "men", "", now, now.Add(24*time.Hour), nil, 2, nil, false)
		_ = eventRepo.Save(ctx, eNoMatch)

		maxElo := int16(500)
		divLow, _ := divisionDomain.NewDivision("d_low", "Low", 1, 0, &maxElo, "both", "#000000")
		noMatchDivRepo := newMockDivisionRepo()
		noMatchDivRepo.divisions["d_low"] = divLow

		ucNoMatch := match.NewCreateMatchUseCase(matchRepo, playerRepo, eventRepo, noMatchDivRepo)
		m, err := ucNoMatch.Execute(ctx, "e_no_match", "singles", []string{"p1"}, []string{"p2"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.DivisionID != "" {
			t.Errorf("expected empty division for out-of-range elo, got %s", m.DivisionID)
		}
	})

	t.Run("matchRepo Save error is propagated", func(t *testing.T) {
		failRepo := newMockMatchRepo()
		failRepo.saveErr = errors.New("save failed")
		ucFail := match.NewCreateMatchUseCase(failRepo, playerRepo, eventRepo, divisionRepo)
		_, err := ucFail.Execute(ctx, "e1", "singles", []string{"p1"}, []string{"p2"})
		if err == nil {
			t.Fatal("expected error when Save fails")
		}
	})
}

// div1ForErrTest returns a division whose presence under the "error_id" key
// forces mockDivisionRepo.GetAll to return an error (see mockDivisionRepo.GetAll).
func div1ForErrTest() *divisionDomain.Division {
	d, _ := divisionDomain.NewDivision("error_id", "Err", 1, 0, nil, "both", "#000000")
	return d
}

func TestStartMatchUseCase(t *testing.T) {
	matchRepo := newMockMatchRepo()
	eventRepo := newMockEventRepo()
	grandRepo := newMockGrandRepo()
	playerRepo := newMockPlayerRepo()
	divisionRepo := newMockDivisionRepo()

	now := time.Now()
	e, _ := eventdomain.NewEvent("e1", "Event 1", "singles", "single_elimination", "men", "", now, now.Add(24*time.Hour), nil, 2, nil, false)
	_ = eventRepo.Save(context.Background(), e)

	p1, _ := playerDomain.NewPlayer("p1", "Alice", "Smith", now, "F", "USA", "", "1")
	p2, _ := playerDomain.NewPlayer("p2", "Bob", "Jones", now, "M", "USA", "", "2")

	createUC := match.NewCreateMatchUseCase(matchRepo, playerRepo, eventRepo, divisionRepo)
	uc := match.NewStartMatchUseCase(matchRepo, eventRepo, grandRepo, createUC)
	ctx := context.Background()

	m := &eventdomain.Match{
		ID:      "m1",
		EventID: "e1",
		TeamA:   []*playerDomain.Player{p1},
		TeamB:   []*playerDomain.Player{p2},
		Status:  "scheduled",
	}
	_ = matchRepo.Save(ctx, m)

	t.Run("manual table assignment success", func(t *testing.T) {
		tbl := 3
		cmd := eventdomain.StartMatchCommand{
			MatchID:     "m1",
			TableNumber: &tbl,
		}
		res, err := uc.Execute(ctx, cmd)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.TableNumber != 3 {
			t.Errorf("expected table 3, got %d", res.TableNumber)
		}
		if res.PlayerAName != "Alice Smith" || res.PlayerBName != "Bob Jones" {
			t.Errorf("unexpected player names: %s vs %s", res.PlayerAName, res.PlayerBName)
		}
	})

	t.Run("manual table assignment occupied error", func(t *testing.T) {
		matchRepo.occupiedTables[1] = true
		tbl := 1
		cmd := eventdomain.StartMatchCommand{
			MatchID:     "m1",
			TableNumber: &tbl,
		}
		_, err := uc.Execute(ctx, cmd)
		if err == nil {
			t.Fatal("expected error for occupied table")
		}
	})

	t.Run("match not found", func(t *testing.T) {
		cmd := eventdomain.StartMatchCommand{MatchID: "invalid_match"}
		_, err := uc.Execute(ctx, cmd)
		if err == nil {
			t.Fatal("expected error for match not found")
		}
	})

	t.Run("event not found", func(t *testing.T) {
		m2 := &eventdomain.Match{ID: "m2", EventID: "invalid_event"}
		_ = matchRepo.Save(ctx, m2)
		cmd := eventdomain.StartMatchCommand{MatchID: "m2"}
		_, err := uc.Execute(ctx, cmd)
		if err == nil {
			t.Fatal("expected error for event not found")
		}
	})

	t.Run("no tables available", func(t *testing.T) {
		m3 := &eventdomain.Match{ID: "m3", EventID: "e1"}
		_ = matchRepo.Save(ctx, m3)

		// Occupy all tables (assuming totalTables defaults to 4 or 2 based on e1.NumTables)
		matchRepo.occupiedTables[1] = true
		matchRepo.occupiedTables[2] = true
		matchRepo.occupiedTables[3] = true
		matchRepo.occupiedTables[4] = true

		cmd := eventdomain.StartMatchCommand{MatchID: "m3"}
		_, err := uc.Execute(ctx, cmd)
		if err == nil || err != eventdomain.ErrTableOccupied {
			t.Fatalf("expected ErrTableOccupied, got %v", err)
		}
	})

	t.Run("auto-assign priority table", func(t *testing.T) {
		eventID := "g1"
		eWithGrand := &eventdomain.Event{ID: "e_grand", NumTables: 4, TournamentID: &eventID}
		_ = eventRepo.Save(ctx, eWithGrand)
		mGrand := &eventdomain.Match{ID: "m_grand", EventID: "e_grand", DivisionID: "div1"}
		_ = matchRepo.Save(ctx, mGrand)

		g, _ := tournamentdomain.NewTournament("g1", "Grand", nil, true, now, now)
		g.TablePriorities = map[string][]int{"div1": {3, 4}}
		_ = grandRepo.Save(ctx, g)

		// Free table 3, occupy table 1 and 2
		matchRepo.occupiedTables[1] = true
		matchRepo.occupiedTables[2] = true
		matchRepo.occupiedTables[3] = false
		matchRepo.occupiedTables[4] = false

		cmd := eventdomain.StartMatchCommand{MatchID: "m_grand"}
		res, err := uc.Execute(ctx, cmd)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.TableNumber != 3 {
			t.Errorf("expected priority table 3, got %d", res.TableNumber)
		}
	})

	t.Run("high priority assignment", func(t *testing.T) {
		mHigh := &eventdomain.Match{ID: "m_high", EventID: "e1", Stage: "final"}
		_ = matchRepo.Save(ctx, mHigh)

		matchRepo.occupiedTables[1] = false
		matchRepo.occupiedTables[2] = false

		cmd := eventdomain.StartMatchCommand{MatchID: "m_high"}
		res, err := uc.Execute(ctx, cmd)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.TableNumber != 1 {
			t.Errorf("expected high priority table 1, got %d", res.TableNumber)
		}
	})

	t.Run("high priority falls back to table 2 when table 1 occupied", func(t *testing.T) {
		mHigh2 := &eventdomain.Match{ID: "m_high2", EventID: "e1", Stage: "final"}
		_ = matchRepo.Save(ctx, mHigh2)

		matchRepo.occupiedTables[1] = true
		matchRepo.occupiedTables[2] = false
		matchRepo.occupiedTables[3] = true
		matchRepo.occupiedTables[4] = true

		cmd := eventdomain.StartMatchCommand{MatchID: "m_high2"}
		res, err := uc.Execute(ctx, cmd)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.TableNumber != 2 {
			t.Errorf("expected high priority fallback table 2, got %d", res.TableNumber)
		}
	})

	t.Run("high priority falls back to first available when 1 and 2 occupied", func(t *testing.T) {
		mHigh3 := &eventdomain.Match{ID: "m_high3", EventID: "e1", Stage: "final"}
		_ = matchRepo.Save(ctx, mHigh3)

		matchRepo.occupiedTables[1] = true
		matchRepo.occupiedTables[2] = true
		matchRepo.occupiedTables[3] = false
		matchRepo.occupiedTables[4] = false

		cmd := eventdomain.StartMatchCommand{MatchID: "m_high3"}
		res, err := uc.Execute(ctx, cmd)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.TableNumber != 3 {
			t.Errorf("expected fallback to first available table 3, got %d", res.TableNumber)
		}
	})

	t.Run("normal priority picks highest table >= 3", func(t *testing.T) {
		mNorm := &eventdomain.Match{ID: "m_norm", EventID: "e1"}
		_ = matchRepo.Save(ctx, mNorm)

		matchRepo.occupiedTables[1] = true
		matchRepo.occupiedTables[2] = true
		matchRepo.occupiedTables[3] = false
		matchRepo.occupiedTables[4] = false

		cmd := eventdomain.StartMatchCommand{MatchID: "m_norm"}
		res, err := uc.Execute(ctx, cmd)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.TableNumber != 4 {
			t.Errorf("expected highest table >= 3 (table 4), got %d", res.TableNumber)
		}
	})

	t.Run("normal priority falls back to table 2 when no table >= 3 available", func(t *testing.T) {
		mNorm2 := &eventdomain.Match{ID: "m_norm2", EventID: "e1"}
		_ = matchRepo.Save(ctx, mNorm2)

		matchRepo.occupiedTables[1] = true
		matchRepo.occupiedTables[2] = false
		matchRepo.occupiedTables[3] = true
		matchRepo.occupiedTables[4] = true

		cmd := eventdomain.StartMatchCommand{MatchID: "m_norm2"}
		res, err := uc.Execute(ctx, cmd)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.TableNumber != 2 {
			t.Errorf("expected fallback table 2, got %d", res.TableNumber)
		}
	})

	t.Run("normal priority falls back to table 1 when table 2 occupied", func(t *testing.T) {
		mNorm3 := &eventdomain.Match{ID: "m_norm3", EventID: "e1"}
		_ = matchRepo.Save(ctx, mNorm3)

		matchRepo.occupiedTables[1] = false
		matchRepo.occupiedTables[2] = true
		matchRepo.occupiedTables[3] = true
		matchRepo.occupiedTables[4] = true

		cmd := eventdomain.StartMatchCommand{MatchID: "m_norm3"}
		res, err := uc.Execute(ctx, cmd)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.TableNumber != 1 {
			t.Errorf("expected fallback table 1, got %d", res.TableNumber)
		}
	})

	t.Run("matchRepo Save error is propagated", func(t *testing.T) {
		failRepo := newMockMatchRepo()
		mFail := &eventdomain.Match{ID: "m_fail", EventID: "e1"}
		_ = failRepo.Save(ctx, mFail)
		failRepo.saveErr = errors.New("save failed")

		ucFail := match.NewStartMatchUseCase(failRepo, eventRepo, grandRepo, createUC)
		tbl := 1
		_, err := ucFail.Execute(ctx, eventdomain.StartMatchCommand{MatchID: "m_fail", TableNumber: &tbl})
		if err == nil {
			t.Fatal("expected error when Save fails")
		}
	})
}

func TestUpdateMatchScoreUseCase(t *testing.T) {
	matchRepo := newMockMatchRepo()
	eventRepo := newMockEventRepo()
	ctx := context.Background()

	now := time.Now()
	e, _ := eventdomain.NewEvent("e1", "Event 1", "singles", "single_elimination", "men", "", now, now.Add(24*time.Hour), nil, 2, nil, false)
	_ = eventRepo.Save(ctx, e)

	m := &eventdomain.Match{ID: "m1", EventID: "e1"}
	_ = matchRepo.Save(ctx, m)

	uc := match.NewUpdateMatchScoreUseCase(matchRepo, eventRepo)

	t.Run("ParseSetScores valid and invalid", func(t *testing.T) {
		sets, err := match.ParseSetScores([]string{"11-8", "9-11", "11-5"})
		if err != nil {
			t.Fatalf("unexpected parse error: %v", err)
		}
		if len(sets) != 3 || sets[0].ScoreA != 11 || sets[0].ScoreB != 8 {
			t.Errorf("unexpected sets: %v", sets)
		}

		_, err = match.ParseSetScores([]string{"invalid"})
		if err == nil {
			t.Fatal("expected parse error for invalid score string")
		}
	})

	t.Run("ParseSetScores skips blank entries", func(t *testing.T) {
		sets, err := match.ParseSetScores([]string{"11-8", "  ", ""})
		if err != nil {
			t.Fatalf("unexpected parse error: %v", err)
		}
		if len(sets) != 1 {
			t.Errorf("expected blank entries to be skipped, got %d sets", len(sets))
		}
	})

	t.Run("ParseSetScores invalid score A", func(t *testing.T) {
		_, err := match.ParseSetScores([]string{"a-8"})
		if err == nil {
			t.Fatal("expected error for non-numeric score A")
		}
	})

	t.Run("ParseSetScores invalid score B", func(t *testing.T) {
		_, err := match.ParseSetScores([]string{"8-b"})
		if err == nil {
			t.Fatal("expected error for non-numeric score B")
		}
	})

	t.Run("execute update score", func(t *testing.T) {
		err := uc.Execute(ctx, "m1", []string{"11-9", "11-7"}, "e1", "group", false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !matchRepo.scoresUpdated {
			t.Error("expected scoresUpdated to be true")
		}
	})

	t.Run("execute with divisioned match", func(t *testing.T) {
		e.Matches = append(e.Matches, eventdomain.Match{ID: "m1", DivisionID: "div1"})
		err := uc.Execute(ctx, "m1", []string{"11-9", "11-7"}, "e1", "group", false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("execute with invalid raw scores", func(t *testing.T) {
		err := uc.Execute(ctx, "m1", []string{"invalid"}, "e1", "group", false)
		if err == nil {
			t.Fatal("expected error for invalid raw score")
		}
	})

	t.Run("execute with nonexistent tournament", func(t *testing.T) {
		err := uc.Execute(ctx, "m1", []string{"11-9"}, "nonexistent", "group", false)
		if err == nil {
			t.Fatal("expected error for nonexistent tournament")
		}
	})

	t.Run("execute double forfeit", func(t *testing.T) {
		err := uc.ExecuteDoubleForfeit(ctx, "m1", "e1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.Status != "double_forfeit" {
			t.Errorf("expected status double_forfeit, got %q", m.Status)
		}
		if m.WinnerTeam != "" {
			t.Errorf("expected no winner, got %q", m.WinnerTeam)
		}
	})

	t.Run("execute walkover builds sets from the stage rule", func(t *testing.T) {
		rule := e.GetEffectiveStageRule("group")
		for _, side := range []string{"A", "B"} {
			if err := uc.ExecuteWalkover(ctx, "m1", "e1", "group", side); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !m.IsForfeit {
				t.Error("expected IsForfeit")
			}
			if len(m.Sets) != rule.BestOf/2+1 {
				t.Fatalf("expected %d sets, got %d", rule.BestOf/2+1, len(m.Sets))
			}
			s := m.Sets[0]
			if (side == "A") != (s.ScoreB > s.ScoreA) {
				t.Errorf("forfeit by %s should make the other side win sets, got %+v", side, s)
			}
		}
	})

	t.Run("execute walkover rejects invalid side", func(t *testing.T) {
		if err := uc.ExecuteWalkover(ctx, "m1", "e1", "group", "X"); err == nil {
			t.Fatal("expected error for invalid side")
		}
	})

	t.Run("execute walkover on nonexistent tournament", func(t *testing.T) {
		if err := uc.ExecuteWalkover(ctx, "m1", "nonexistent", "group", "A"); err == nil {
			t.Fatal("expected error for nonexistent tournament")
		}
	})

	t.Run("execute double forfeit on nonexistent tournament", func(t *testing.T) {
		err := uc.ExecuteDoubleForfeit(ctx, "m1", "nonexistent")
		if err == nil {
			t.Fatal("expected error for nonexistent tournament")
		}
	})

	t.Run("execute on finished tournament error", func(t *testing.T) {
		e.Status = "finished"
		err := uc.Execute(ctx, "m1", []string{"11-9"}, "e1", "group", false)
		if err == nil {
			t.Fatal("expected error on finished tournament")
		}
	})

	t.Run("execute walkover on finished tournament error", func(t *testing.T) {
		if err := uc.ExecuteWalkover(ctx, "m1", "e1", "group", "A"); err == nil {
			t.Fatal("expected error on finished tournament")
		}
	})

	t.Run("execute double forfeit on finished tournament error", func(t *testing.T) {
		err := uc.ExecuteDoubleForfeit(ctx, "m1", "e1")
		if err == nil {
			t.Fatal("expected error on finished tournament")
		}
	})
}

func TestGetMatchesUseCase(t *testing.T) {
	matchRepo := newMockMatchRepo()
	ctx := context.Background()

	m1 := &eventdomain.Match{ID: "m1", EventID: "e1", MatchType: "singles", Status: "finished", WinnerTeam: "A"}
	m2 := &eventdomain.Match{ID: "m2", EventID: "e1", MatchType: "singles", Status: "scheduled"}
	_ = matchRepo.Save(ctx, m1)
	_ = matchRepo.Save(ctx, m2)

	uc := match.NewGetMatchesUseCase(matchRepo)

	t.Run("returns views for all matches", func(t *testing.T) {
		views, err := uc.GetAllViews(ctx)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(views) != 2 {
			t.Errorf("expected 2 views, got %d", len(views))
		}
	})

	t.Run("propagates repo error", func(t *testing.T) {
		errRepo := newMockMatchRepo()
		errRepo.getAllErr = errors.New("db error")
		errUC := match.NewGetMatchesUseCase(errRepo)
		_, err := errUC.GetAllViews(ctx)
		if err == nil {
			t.Fatal("expected error to propagate from GetAll")
		}
	})
}

func TestTeamMatchOrchestratorUseCase(t *testing.T) {
	matchRepo := newMockMatchRepo()
	uc := match.NewTeamMatchOrchestratorUseCase(matchRepo)
	ctx := context.Background()

	p1, _ := playerDomain.NewPlayer("p1", "P1", "A", time.Now(), "M", "USA", "", "1")
	p2, _ := playerDomain.NewPlayer("p2", "P2", "A", time.Now(), "M", "USA", "", "2")
	p3, _ := playerDomain.NewPlayer("p3", "P3", "A", time.Now(), "M", "USA", "", "3")

	p4, _ := playerDomain.NewPlayer("p4", "P4", "B", time.Now(), "M", "USA", "", "4")
	p5, _ := playerDomain.NewPlayer("p5", "P5", "B", time.Now(), "M", "USA", "", "5")
	p6, _ := playerDomain.NewPlayer("p6", "P6", "B", time.Now(), "M", "USA", "", "6")

	teamA := &eventdomain.Team{ID: "tA", Name: "Team A", Players: []*playerDomain.Player{p1, p2, p3}}
	teamB := &eventdomain.Team{ID: "tB", Name: "Team B", Players: []*playerDomain.Player{p4, p5, p6}}

	t.Run("EnsureTeamSubMatches when none exist", func(t *testing.T) {
		err := uc.EnsureTeamSubMatches(ctx, "mParent", teamA, teamB, "olympic", "group")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !matchRepo.subCreated {
			t.Error("expected subCreated to be true")
		}
	})

	t.Run("UpdateTeamSquads with valid squads", func(t *testing.T) {
		matchRepo.subMatches["mParent"] = []*eventdomain.Match{
			{ID: "sub1", RoundNumber: 1},
			{ID: "sub2", RoundNumber: 2},
		}

		err := uc.UpdateTeamSquads(
			ctx,
			"mParent",
			[]string{"p1", "p2", "p3"},
			[]string{"p4", "p5", "p6"},
			"olympic",
			"group",
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !matchRepo.squadsUpdated {
			t.Error("expected squadsUpdated to be true")
		}
	})

	t.Run("UpdateTeamSquads corbillon: 2 players, doubles default to A and B", func(t *testing.T) {
		matchRepo.subMatches["mParent"] = []*eventdomain.Match{{ID: "d", RoundNumber: 3}}
		if err := uc.UpdateTeamSquads(ctx, "mParent", []string{"p1", "p2"}, []string{"p4", "p5"}, "corbillon", "group"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		a := matchRepo.lastAssignments[0]
		if a.TeamAPlayer1ID != "p1" || a.TeamAPlayer2ID != "p2" || a.TeamBPlayer1ID != "p4" || a.TeamBPlayer2ID != "p5" {
			t.Fatalf("unexpected default doubles pair: %+v", a)
		}
	})

	t.Run("UpdateTeamSquads corbillon: chosen doubles pair, not the singles players", func(t *testing.T) {
		matchRepo.subMatches["mParent"] = []*eventdomain.Match{{ID: "d", RoundNumber: 3}}
		if err := uc.UpdateTeamSquads(ctx, "mParent", []string{"p1", "p2", "p3", "p1"}, []string{"p4", "p5", "p6", "p5"}, "corbillon", "group"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		a := matchRepo.lastAssignments[0]
		if a.TeamAPlayer1ID != "p3" || a.TeamAPlayer2ID != "p1" || a.TeamBPlayer1ID != "p6" || a.TeamBPlayer2ID != "p5" {
			t.Fatalf("unexpected chosen doubles pair: %+v", a)
		}
	})

	t.Run("UpdateTeamSquads corbillon: doubles pair must be two players", func(t *testing.T) {
		if err := uc.UpdateTeamSquads(ctx, "mParent", []string{"p1", "p2", "p3", "p3"}, []string{"p4", "p5"}, "corbillon", "group"); err == nil {
			t.Fatal("expected error for same player twice")
		}
	})

	t.Run("UpdateTeamSquads with short squads error", func(t *testing.T) {
		err := uc.UpdateTeamSquads(
			ctx,
			"mParent",
			[]string{"p1", "p2"},
			[]string{"p4", "p5", "p6"},
			"olympic",
			"group",
		)
		if err == nil {
			t.Fatal("expected error for short squad")
		}
	})

	t.Run("EnsureTeamSubMatches when subs already exist", func(t *testing.T) {
		alreadyRepo := newMockMatchRepo()
		alreadyRepo.subMatches["mExisting"] = []*eventdomain.Match{{ID: "sub1", RoundNumber: 1}}
		alreadyUC := match.NewTeamMatchOrchestratorUseCase(alreadyRepo)
		err := alreadyUC.EnsureTeamSubMatches(ctx, "mExisting", teamA, teamB, "olympic", "group")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if alreadyRepo.subCreated {
			t.Error("expected subCreated to remain false when subs already exist")
		}
	})

	t.Run("EnsureTeamSubMatches with missing team players errors", func(t *testing.T) {
		emptyTeam := &eventdomain.Team{ID: "tEmpty"}
		err := uc.EnsureTeamSubMatches(ctx, "mNoPlayers", emptyTeam, teamB, "olympic", "group")
		if err == nil {
			t.Fatal("expected error when a team has no players")
		}
		err = uc.EnsureTeamSubMatches(ctx, "mNoPlayers", nil, teamB, "olympic", "group")
		if err == nil {
			t.Fatal("expected error when team A is nil")
		}
	})

	t.Run("EnsureTeamSubMatches propagates GetSubMatches error", func(t *testing.T) {
		errRepo := newMockMatchRepo()
		errRepo.getSubMatchesErr = errors.New("db error")
		errUC := match.NewTeamMatchOrchestratorUseCase(errRepo)
		err := errUC.EnsureTeamSubMatches(ctx, "mParent", teamA, teamB, "olympic", "group")
		if err == nil {
			t.Fatal("expected GetSubMatches error to propagate")
		}
	})

	t.Run("UpdateTeamSquads propagates GetSubMatches error", func(t *testing.T) {
		errRepo := newMockMatchRepo()
		errRepo.getSubMatchesErr = errors.New("db error")
		errUC := match.NewTeamMatchOrchestratorUseCase(errRepo)
		err := errUC.UpdateTeamSquads(ctx, "mParent", []string{"p1", "p2", "p3"}, []string{"p4", "p5", "p6"}, "olympic", "group")
		if err == nil {
			t.Fatal("expected GetSubMatches error to propagate")
		}
	})

	t.Run("UpdateTeamSquads with no sub-matches errors", func(t *testing.T) {
		freshRepo := newMockMatchRepo()
		freshUC := match.NewTeamMatchOrchestratorUseCase(freshRepo)
		err := freshUC.UpdateTeamSquads(ctx, "mNoSubs", []string{"p1", "p2", "p3"}, []string{"p4", "p5", "p6"}, "olympic", "group")
		if err == nil {
			t.Fatal("expected error when sub-matches do not exist")
		}
	})

	t.Run("UpdateTeamSquads covers all olympic rounds", func(t *testing.T) {
		olympicRepo := newMockMatchRepo()
		olympicRepo.subMatches["mOlympic"] = []*eventdomain.Match{
			{ID: "sub1", RoundNumber: 1},
			{ID: "sub2", RoundNumber: 2},
			{ID: "sub3", RoundNumber: 3},
			{ID: "sub4", RoundNumber: 4},
			{ID: "sub5", RoundNumber: 5},
		}
		olympicUC := match.NewTeamMatchOrchestratorUseCase(olympicRepo)
		err := olympicUC.UpdateTeamSquads(ctx, "mOlympic", []string{"p1", "p2", "p3"}, []string{"p4", "p5", "p6"}, "olympic", "group")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !olympicRepo.squadsUpdated {
			t.Error("expected squadsUpdated to be true")
		}
	})

	t.Run("UpdateTeamSquads covers all corbillon rounds with default format", func(t *testing.T) {
		corbillonRepo := newMockMatchRepo()
		corbillonRepo.subMatches["mCorbillon"] = []*eventdomain.Match{
			{ID: "sub1", RoundNumber: 1},
			{ID: "sub2", RoundNumber: 2},
			{ID: "sub3", RoundNumber: 3},
			{ID: "sub4", RoundNumber: 4},
			{ID: "sub5", RoundNumber: 5},
		}
		corbillonUC := match.NewTeamMatchOrchestratorUseCase(corbillonRepo)
		err := corbillonUC.UpdateTeamSquads(ctx, "mCorbillon", []string{"p1", "p2", "p3"}, []string{"p4", "p5", "p6"}, "corbillon", "group")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !corbillonRepo.squadsUpdated {
			t.Error("expected squadsUpdated to be true")
		}
	})
}

func TestIsValidID(t *testing.T) {
	cases := map[string]bool{
		"":          false,
		"nil":       false,
		"null":      false,
		"undefined": false,
		"m1":        true,
		"550e8400":  true,
	}
	for id, want := range cases {
		if got := match.IsValidIDForTest(id); got != want {
			t.Errorf("isValidID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestGetSubMatchAlignments(t *testing.T) {
	cases := []struct {
		round      int
		teamFormat string
		wantA      string
		wantB      string
	}{
		{1, "olympic", "A & B", "X & Y"},
		{2, "olympic", "C", "Z"},
		{3, "olympic", "A", "X"},
		{4, "olympic", "B", "Y"},
		{5, "olympic", "C", "X"},
		{6, "olympic", "", ""},
		{1, "swaythling", "A", "X"},
		{2, "swaythling", "B", "Y"},
		{3, "swaythling", "C", "Z"},
		{4, "swaythling", "A", "Y"},
		{5, "swaythling", "B", "X"},
		{1, "corbillon", "A", "X"},
		{2, "corbillon", "B", "Y"},
		{3, "corbillon", "A & B", "X & Y"},
		{4, "corbillon", "A", "Y"},
		{5, "corbillon", "B", "X"},
		{1, "", "A & B", "X & Y"}, // empty format defaults to olympic
	}
	for _, c := range cases {
		gotA, gotB := match.GetSubMatchAlignmentsForTest(c.round, c.teamFormat)
		if gotA != c.wantA || gotB != c.wantB {
			t.Errorf("getSubMatchAlignments(%d, %q) = (%q, %q), want (%q, %q)", c.round, c.teamFormat, gotA, gotB, c.wantA, c.wantB)
		}
	}
}

func (m *mockMatchRepo) GetState(ctx context.Context, id string) (*eventdomain.Match, error) {
	return m.GetByID(ctx, id)
}
func (m *mockMatchRepo) GetSets(ctx context.Context, matchID string) ([]eventdomain.MatchSet, error) {
	return nil, nil
}

func (m *mockEventRepo) GetSnapshotsByEvents(ctx context.Context, ids []string) (map[string][]eventdomain.ParticipantSnapshot, error) {
	out := map[string][]eventdomain.ParticipantSnapshot{}
	for _, id := range ids {
		if snaps, err := m.GetParticipantSnapshots(ctx, id); err == nil {
			out[id] = snaps
		}
	}
	return out, nil
}

func (m *mockGrandRepo) GetHeaders(ctx context.Context, ids []string) ([]*tournamentdomain.Tournament, error) {
	var out []*tournamentdomain.Tournament
	for _, id := range ids {
		if t, err := m.GetByID(ctx, id); err == nil && t != nil {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *mockMatchRepo) SaveAll(ctx context.Context, matches []*eventdomain.Match) error {
	for _, match := range matches {
		if err := m.Save(ctx, match); err != nil {
			return err
		}
	}
	return nil
}

func (m *mockPlayerRepo) Standing(context.Context, string, string) (int, int, error) {
	return 0, 0, nil
}

func TestStartMatchUseCase_MoveTable(t *testing.T) {
	matchRepo := newMockMatchRepo()
	uc := match.NewStartMatchUseCase(matchRepo, newMockEventRepo(), newMockGrandRepo(), nil)
	ctx := context.Background()
	two := 2
	_ = matchRepo.Save(ctx, &eventdomain.Match{ID: "run", EventID: "e1", Status: eventdomain.StatusInProgress, TableNumber: &two})
	_ = matchRepo.Save(ctx, &eventdomain.Match{ID: "wait", EventID: "e1", Status: eventdomain.StatusScheduled})

	if ev, err := uc.MoveTable(ctx, "run", 5); err != nil || ev != "e1" || *matchRepo.matches["run"].TableNumber != 5 {
		t.Fatalf("a running match moves to a free table: event %q, err %v", ev, err)
	}
	matchRepo.occupiedTables[6] = true
	if _, err := uc.MoveTable(ctx, "run", 6); !errors.Is(err, eventdomain.ErrTableOccupied) {
		t.Fatalf("a taken table is refused, got %v", err)
	}
	if _, err := uc.MoveTable(ctx, "wait", 3); err == nil {
		t.Fatal("a match not yet started has no table to move")
	}
	if _, err := uc.MoveTable(ctx, "run", 0); err == nil {
		t.Fatal("table numbers start at 1")
	}
	if _, err := uc.MoveTable(ctx, "missing", 3); err == nil {
		t.Fatal("an unknown match is refused")
	}
}

func (m *mockPlayerRepo) FindByName(ctx context.Context, first, second, last, secondLast, country string) (*playerDomain.Player, error) {
	for _, p := range m.players {
		if strings.EqualFold(p.FirstName, first) && strings.EqualFold(p.SecondName, second) && strings.EqualFold(p.LastName, last) &&
			strings.EqualFold(p.SecondLastName, secondLast) && (country == "" || strings.EqualFold(p.Country, country)) {
			return p, nil
		}
	}
	return nil, nil
}

func (m *mockPlayerRepo) GetClaimed(ctx context.Context) ([]*playerDomain.Player, error) {
	var out []*playerDomain.Player
	for _, p := range m.players {
		if p.ClaimedByAccountID != nil {
			out = append(out, p)
		}
	}
	return out, nil
}
