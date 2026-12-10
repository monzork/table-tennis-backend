package event

import (
	"context"
	"errors"
	"strings"

	divisionDomain "table-tennis-backend/internal/domain/division"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/idgen"
	playerDomain "table-tennis-backend/internal/domain/player"
	tournamentdomain "table-tennis-backend/internal/domain/tournament"
	"table-tennis-backend/internal/domain/tournaments"
	"table-tennis-backend/internal/infrastructure/identity"
)

func init() {
	idgen.Register(identity.NewUUIDGenerator())
}

var errNotFound = errors.New("not found")

// ─── event.Repository mock ─────────────────────────────────────────────────

type mockRepo struct {
	events map[string]*eventdomain.Event

	getErr                   error
	getAllErr                error
	saveErr                  error
	updateErr                error
	updateGroupsErr          error
	deleteErr                error
	snapshotsErr             error
	snapshots                []eventdomain.ParticipantSnapshot
	officialsErr             error
	officials                []eventdomain.ParticipantSnapshot
	addOfficialErr           error
	removeOfficErr           error
	addParticipErr           error
	removeParticiErr         error
	saveTeamErr              error
	deleteTeamErr            error
	addToTeamErr             error
	removeFromTeamErr        error
	numTables                int
	numTablesErr             error
	pinLookup                string
	pinLookupErr             error
	updateEloBeforeErr       error
	updateParticipantsEloErr error
	updateEventIDBulkErr     error

	saveCalls         int
	updateCalls       int
	updateGroupsCalls int
	deleteCalls       int

	placementResults map[string]map[string]eventdomain.PlacementDetail // eventID -> playerID -> detail
	savePlacementErr error
}

func newMockRepo() *mockRepo {
	return &mockRepo{events: make(map[string]*eventdomain.Event)}
}

func (m *mockRepo) Save(ctx context.Context, t *eventdomain.Event) error {
	m.saveCalls++
	if m.saveErr != nil {
		return m.saveErr
	}
	m.events[t.ID] = t
	return nil
}

func (m *mockRepo) GetByID(ctx context.Context, id string) (*eventdomain.Event, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	t, ok := m.events[id]
	if !ok {
		return nil, errNotFound
	}
	return t, nil
}

func (m *mockRepo) GetMeta(ctx context.Context, id string) (*eventdomain.Event, error) {
	return m.GetByID(ctx, id)
}

func (m *mockRepo) GetByIDLite(ctx context.Context, id string) (*eventdomain.Event, error) {
	return m.GetByID(ctx, id)
}

func (m *mockRepo) GetAll(ctx context.Context) ([]*eventdomain.Event, error) {
	if m.getAllErr != nil {
		return nil, m.getAllErr
	}
	var res []*eventdomain.Event
	for _, t := range m.events {
		res = append(res, t)
	}
	return res, nil
}

func (m *mockRepo) Update(ctx context.Context, t *eventdomain.Event) error {
	m.updateCalls++
	if m.updateErr != nil {
		return m.updateErr
	}
	m.events[t.ID] = t
	return nil
}

func (m *mockRepo) UpdateEventIDBulk(ctx context.Context, tournamentIDs []string, eventID string) error {
	return m.updateEventIDBulkErr
}

func (m *mockRepo) UpdateGroups(ctx context.Context, t *eventdomain.Event) error {
	m.updateGroupsCalls++
	if m.updateGroupsErr != nil {
		return m.updateGroupsErr
	}
	m.events[t.ID] = t
	return nil
}

func (m *mockRepo) Delete(ctx context.Context, id string) error {
	m.deleteCalls++
	if m.deleteErr != nil {
		return m.deleteErr
	}
	delete(m.events, id)
	return nil
}

func (m *mockRepo) UpdateParticipantElo(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	return nil
}

func (m *mockRepo) UpdateParticipantsElo(ctx context.Context, tournamentID string, ageCategory string, players []*playerDomain.Player) error {
	return m.updateParticipantsEloErr
}

func (m *mockRepo) UpdateParticipantEloBefore(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	return m.updateEloBeforeErr
}

func (m *mockRepo) AddParticipant(ctx context.Context, tournamentID string, playerID string, singlesElo, doublesElo int16) error {
	return m.addParticipErr
}

func (m *mockRepo) RemoveParticipant(ctx context.Context, tournamentID string, playerID string) error {
	return m.removeParticiErr
}

func (m *mockRepo) SaveTeam(ctx context.Context, team *eventdomain.Team) error {
	return m.saveTeamErr
}

func (m *mockRepo) DeleteTeam(ctx context.Context, id string) error {
	return m.deleteTeamErr
}

func (m *mockRepo) AddPlayerToTeam(ctx context.Context, teamID string, playerID string) error {
	return m.addToTeamErr
}

func (m *mockRepo) RemovePlayerFromTeam(ctx context.Context, teamID string, playerID string) error {
	return m.removeFromTeamErr
}

func (m *mockRepo) GetParticipantSnapshots(ctx context.Context, tournamentID string) ([]eventdomain.ParticipantSnapshot, error) {
	if m.snapshotsErr != nil {
		return nil, m.snapshotsErr
	}
	return m.snapshots, nil
}

func (m *mockRepo) GetParticipantOrOfficialByPIN(ctx context.Context, tournamentID string, pin string) (string, error) {
	return m.pinLookup, m.pinLookupErr
}

func (m *mockRepo) GetPreviousEloSnapshots(ctx context.Context, rankType string, ageCategory string) (map[string]int16, error) {
	return nil, nil
}

func (m *mockRepo) SavePlacementResults(ctx context.Context, eventID string, results map[string]eventdomain.PlacementDetail) error {
	if m.savePlacementErr != nil {
		return m.savePlacementErr
	}
	if m.placementResults == nil {
		m.placementResults = make(map[string]map[string]eventdomain.PlacementDetail)
	}
	m.placementResults[eventID] = results
	return nil
}

func (m *mockRepo) GetPlacementHistoryByPlayerID(ctx context.Context, playerID string) ([]eventdomain.PlacementRecord, error) {
	return nil, nil
}

func (m *mockRepo) AddOfficial(ctx context.Context, tournamentID string, playerID string, pin string) error {
	return m.addOfficialErr
}

func (m *mockRepo) RemoveOfficial(ctx context.Context, tournamentID string, playerID string) error {
	return m.removeOfficErr
}

func (m *mockRepo) GetOfficials(ctx context.Context, tournamentID string) ([]eventdomain.ParticipantSnapshot, error) {
	if m.officialsErr != nil {
		return nil, m.officialsErr
	}
	return m.officials, nil
}

func (m *mockRepo) GetTournamentNumTables(ctx context.Context, eventID string) (int, error) {
	return m.numTables, m.numTablesErr
}

func (m *mockRepo) GetByParticipantID(ctx context.Context, playerID string) ([]*eventdomain.Event, error) {
	return nil, nil
}

// ─── event.MatchRepository mock ────────────────────────────────────────────

type mockMatchRepo struct {
	deletedIDs         []string
	unfinishedCount    int
	unfinishedErr      error
	finishedCount      int
	finishedErr        error
	occupiedByEvent    []int
	occupiedByEventErr error
	occupiedByTourn    []int
	occupiedByTournErr error
	hasActivity        bool
	hasActivityErr     error
	deleteByTournErr   error
	saveErr            error
	savedMatches       []*eventdomain.Match
	eloDeltas          map[string][2]*float64
}

func (m *mockMatchRepo) Save(ctx context.Context, match *eventdomain.Match) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.savedMatches = append(m.savedMatches, match)
	return nil
}
func (m *mockMatchRepo) CountUnfinishedMatches(ctx context.Context, tournamentID string) (int, error) {
	return m.unfinishedCount, m.unfinishedErr
}
func (m *mockMatchRepo) GroupStageFinished(ctx context.Context, eventID string) (bool, error) {
	return false, nil
}
func (m *mockMatchRepo) CountFinishedMatches(ctx context.Context, tournamentID string) (int, error) {
	return m.finishedCount, m.finishedErr
}
func (m *mockMatchRepo) GetAll(ctx context.Context) ([]*eventdomain.Match, error) {
	return nil, nil
}
func (m *mockMatchRepo) GetByID(ctx context.Context, id string) (*eventdomain.Match, error) {
	return nil, nil
}
func (m *mockMatchRepo) GetSubMatches(ctx context.Context, parentMatchID string) ([]*eventdomain.Match, error) {
	return nil, nil
}
func (m *mockMatchRepo) GetMatchByParticipants(ctx context.Context, tournamentID, p1ID, p2ID, stage string) (*eventdomain.Match, error) {
	return nil, nil
}
func (m *mockMatchRepo) UpdateScore(ctx context.Context, id string, sets []eventdomain.MatchSet, stageRule eventdomain.StageRule, isForfeit bool) error {
	return nil
}
func (m *mockMatchRepo) DoubleForfeit(ctx context.Context, id string) error {
	return nil
}
func (m *mockMatchRepo) ProposeScore(ctx context.Context, matchID string, sets []eventdomain.MatchSet, proposedByPlayerID string, stageRule eventdomain.StageRule) error {
	return nil
}
func (m *mockMatchRepo) ClearScoreProposal(ctx context.Context, matchID string) error {
	return nil
}
func (m *mockMatchRepo) GetOccupiedTablesByEvent(ctx context.Context, eventID string) ([]int, error) {
	return m.occupiedByEvent, m.occupiedByEventErr
}
func (m *mockMatchRepo) GetOccupiedTablesByTournament(ctx context.Context, tournamentID string) ([]int, error) {
	return m.occupiedByTourn, m.occupiedByTournErr
}
func (m *mockMatchRepo) IsTableOccupiedByOtherMatch(ctx context.Context, matchID string, tableNumber int) (bool, error) {
	return false, nil
}
func (m *mockMatchRepo) UpdateMetadata(ctx context.Context, matchID string, refereeID *string, tableNumber *int) error {
	return nil
}
func (m *mockMatchRepo) ResetMatch(ctx context.Context, matchID string) error {
	return nil
}
func (m *mockMatchRepo) GetInProgressMatchOnTable(ctx context.Context, tableNumber int, tournamentID, eventID string) (*eventdomain.Match, error) {
	return nil, nil
}
func (m *mockMatchRepo) HasStartedOrFinishedMatches(ctx context.Context, tournamentID string) (bool, error) {
	return m.hasActivity, m.hasActivityErr
}
func (m *mockMatchRepo) DeleteMatches(ctx context.Context, ids []string) error {
	m.deletedIDs = append(m.deletedIDs, ids...)
	return nil
}

func (m *mockMatchRepo) DeleteByEvent(ctx context.Context, tournamentID string) error {
	return m.deleteByTournErr
}
func (m *mockMatchRepo) FinishMatch(ctx context.Context, cmd eventdomain.FinishMatchCommand) error {
	return nil
}
func (m *mockMatchRepo) UpdateEloDeltas(ctx context.Context, updates []eventdomain.EloDeltaUpdate) error {
	if m.eloDeltas == nil {
		m.eloDeltas = make(map[string][2]*float64)
	}
	for _, u := range updates {
		m.eloDeltas[u.MatchID] = [2]*float64{u.DeltaA, u.DeltaB}
	}
	return nil
}
func (m *mockMatchRepo) FindOrCreateMatch(ctx context.Context, tournamentID, p1ID, p2ID, stage, matchType string) (string, error) {
	return "", nil
}
func (m *mockMatchRepo) CreateSubMatches(ctx context.Context, cmd eventdomain.CreateSubMatchesCommand) error {
	return nil
}
func (m *mockMatchRepo) UpdateSubMatchSquads(ctx context.Context, cmd eventdomain.UpdateSubMatchSquadsCommand) error {
	return nil
}

// ─── player.Repository mock ────────────────────────────────────────────────

type mockPlayerRepo struct {
	players         map[string]*playerDomain.Player
	getByIdErr      error
	getByIDsErr     error
	saveErr         error
	saveMultipleErr error
	deleteErr       error
	searchErr       error
	getAllErr       error
	savedPlayers    []*playerDomain.Player
}

func newMockPlayerRepo() *mockPlayerRepo {
	return &mockPlayerRepo{players: make(map[string]*playerDomain.Player)}
}

func (m *mockPlayerRepo) GetById(ctx context.Context, id string) (*playerDomain.Player, error) {
	if m.getByIdErr != nil {
		return nil, m.getByIdErr
	}
	p, ok := m.players[id]
	if !ok {
		return nil, errNotFound
	}
	return p, nil
}

func (m *mockPlayerRepo) GetByIDs(ctx context.Context, ids []string) ([]*playerDomain.Player, error) {
	if m.getByIDsErr != nil {
		return nil, m.getByIDsErr
	}
	var res []*playerDomain.Player
	for _, id := range ids {
		if p, ok := m.players[id]; ok {
			res = append(res, p)
		}
	}
	return res, nil
}

func (m *mockPlayerRepo) Save(ctx context.Context, p *playerDomain.Player) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.players[p.ID] = p
	m.savedPlayers = append(m.savedPlayers, p)
	return nil
}

func (m *mockPlayerRepo) SaveMultiple(ctx context.Context, players []*playerDomain.Player) error {
	if m.saveMultipleErr != nil {
		return m.saveMultipleErr
	}
	for _, p := range players {
		m.players[p.ID] = p
	}
	return nil
}

func (m *mockPlayerRepo) UpdateElo(ctx context.Context, players []*playerDomain.Player) error {
	if m.saveMultipleErr != nil {
		return m.saveMultipleErr
	}
	for _, p := range players {
		if existing, ok := m.players[p.ID]; ok {
			existing.SinglesElo = p.SinglesElo
			existing.DoublesElo = p.DoublesElo
		} else {
			m.players[p.ID] = p
		}
	}
	return nil
}

func (m *mockPlayerRepo) UpdateEloForCategory(ctx context.Context, ageCategory string, players []*playerDomain.Player) error {
	if m.saveMultipleErr != nil {
		return m.saveMultipleErr
	}
	for _, p := range players {
		if existing, ok := m.players[p.ID]; ok {
			existing.UpdateEloFor(ageCategory, "singles", p.EloFor(ageCategory, "singles"))
			existing.UpdateEloFor(ageCategory, "doubles", p.EloFor(ageCategory, "doubles"))
		} else {
			m.players[p.ID] = p
		}
	}
	return nil
}

func (m *mockPlayerRepo) UpdateInactivity(ctx context.Context, players []*playerDomain.Player) error {
	if m.saveMultipleErr != nil {
		return m.saveMultipleErr
	}
	for _, p := range players {
		if existing, ok := m.players[p.ID]; ok {
			existing.SinglesElo = p.SinglesElo
			existing.DoublesElo = p.DoublesElo
			existing.MissedFederatedTournaments = p.MissedFederatedTournaments
			existing.Inactive = p.Inactive
		} else {
			m.players[p.ID] = p
		}
	}
	return nil
}

func (m *mockPlayerRepo) Delete(ctx context.Context, id string) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	delete(m.players, id)
	return nil
}

func (m *mockPlayerRepo) Search(ctx context.Context, query string) ([]*playerDomain.Player, error) {
	return nil, m.searchErr
}

func (m *mockPlayerRepo) SearchForSelection(ctx context.Context, query, gender string) ([]*playerDomain.Player, error) {
	return nil, nil
}

func (m *mockPlayerRepo) GetAll(ctx context.Context) ([]*playerDomain.Player, error) {
	if m.getAllErr != nil {
		return nil, m.getAllErr
	}
	var res []*playerDomain.Player
	for _, p := range m.players {
		res = append(res, p)
	}
	return res, nil
}

func (m *mockPlayerRepo) GetAllSingles(ctx context.Context) ([]*playerDomain.Player, error) {
	return m.GetAll(ctx)
}

func (m *mockPlayerRepo) GetAllDoubles(ctx context.Context) ([]*playerDomain.Player, error) {
	return m.GetAll(ctx)
}

func (m *mockPlayerRepo) GetByGuardianAccountID(ctx context.Context, accountID string) ([]*playerDomain.Player, error) {
	return nil, nil
}

// ─── division.Repository mock ──────────────────────────────────────────────

type mockDivisionRepo struct {
	divisions  []*divisionDomain.Division
	getAllErr  error
	getByIdErr error
	saveErr    error
	deleteErr  error
}

func (m *mockDivisionRepo) Save(ctx context.Context, d *divisionDomain.Division) error {
	return m.saveErr
}
func (m *mockDivisionRepo) GetAll(ctx context.Context) ([]*divisionDomain.Division, error) {
	if m.getAllErr != nil {
		return nil, m.getAllErr
	}
	return m.divisions, nil
}
func (m *mockDivisionRepo) Delete(ctx context.Context, id string) error {
	return m.deleteErr
}
func (m *mockDivisionRepo) GetById(ctx context.Context, id string) (*divisionDomain.Division, error) {
	if m.getByIdErr != nil {
		return nil, m.getByIdErr
	}
	for _, d := range m.divisions {
		if d.ID == id {
			return d, nil
		}
	}
	return nil, errNotFound
}

// ─── tournaments.Dispatcher mock ───────────────────────────────────────────

type mockDispatcher struct {
	dispatchedAsync []tournaments.Tournament
	dispatchErr     error
}

func (m *mockDispatcher) Subscribe(eventName string, handler tournaments.EventHandler) {}
func (m *mockDispatcher) Dispatch(ctx context.Context, t tournaments.Tournament) error {
	return m.dispatchErr
}
func (m *mockDispatcher) DispatchAsync(ctx context.Context, t tournaments.Tournament) {
	m.dispatchedAsync = append(m.dispatchedAsync, t)
}

// ─── pdf.Generator mock ────────────────────────────────────────────────────

type mockPdfGenerator struct {
	tournamentReportBytes []byte
	tournamentReportErr   error
	eventReportBytes      []byte
	eventReportErr        error
}

func (m *mockPdfGenerator) GenerateTournamentReport(t *eventdomain.Event, divs []*divisionDomain.Division, lang string) ([]byte, error) {
	return m.tournamentReportBytes, m.tournamentReportErr
}

func (m *mockPdfGenerator) GenerateEventReport(e *tournamentdomain.Tournament, divs []*divisionDomain.Division, includeIDPhotos bool, lang string) ([]byte, error) {
	return m.eventReportBytes, m.eventReportErr
}

// ─── domain/tournament (singular) Repository mock ──────────────────────────

type mockSingleTournamentRepo struct {
	tournaments    map[string]*tournamentdomain.Tournament
	getByIDErr     error
	getByIDDeepErr error
}

func newMockSingleTournamentRepo() *mockSingleTournamentRepo {
	return &mockSingleTournamentRepo{tournaments: make(map[string]*tournamentdomain.Tournament)}
}

func (m *mockSingleTournamentRepo) Save(ctx context.Context, e *tournamentdomain.Tournament) error {
	m.tournaments[e.ID] = e
	return nil
}
func (m *mockSingleTournamentRepo) Update(ctx context.Context, e *tournamentdomain.Tournament) error {
	m.tournaments[e.ID] = e
	return nil
}
func (m *mockSingleTournamentRepo) GetByID(ctx context.Context, id string) (*tournamentdomain.Tournament, error) {
	if m.getByIDErr != nil {
		return nil, m.getByIDErr
	}
	t, ok := m.tournaments[id]
	if !ok {
		return nil, errNotFound
	}
	return t, nil
}
func (m *mockSingleTournamentRepo) GetByIDDeep(ctx context.Context, id string) (*tournamentdomain.Tournament, error) {
	if m.getByIDDeepErr != nil {
		return nil, m.getByIDDeepErr
	}
	t, ok := m.tournaments[id]
	if !ok {
		return nil, errNotFound
	}
	return t, nil
}
func (m *mockSingleTournamentRepo) GetAll(ctx context.Context) ([]*tournamentdomain.Tournament, error) {
	var res []*tournamentdomain.Tournament
	for _, t := range m.tournaments {
		res = append(res, t)
	}
	return res, nil
}
func (m *mockSingleTournamentRepo) Delete(ctx context.Context, id string) error {
	delete(m.tournaments, id)
	return nil
}
func (m *mockSingleTournamentRepo) DeleteEvents(ctx context.Context, ids []string) error {
	return nil
}

func (m *mockMatchRepo) GetState(ctx context.Context, id string) (*eventdomain.Match, error) {
	return m.GetByID(ctx, id)
}
func (m *mockMatchRepo) GetSets(ctx context.Context, matchID string) ([]eventdomain.MatchSet, error) {
	return nil, nil
}

func (m *mockRepo) GetSnapshotsByEvents(ctx context.Context, ids []string) (map[string][]eventdomain.ParticipantSnapshot, error) {
	out := map[string][]eventdomain.ParticipantSnapshot{}
	for _, id := range ids {
		if snaps, err := m.GetParticipantSnapshots(ctx, id); err == nil {
			out[id] = snaps
		}
	}
	return out, nil
}

func (m *mockSingleTournamentRepo) GetHeaders(ctx context.Context, ids []string) ([]*tournamentdomain.Tournament, error) {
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

func (m *mockPlayerRepo) FindByName(ctx context.Context, first, second, last, secondLast, country string) (*playerDomain.Player, error) {
	if m.getAllErr != nil {
		return nil, m.getAllErr
	}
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
