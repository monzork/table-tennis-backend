package handler_test

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	eventApp "table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/domain/bracket"
	divisionDomain "table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/domain/tournament"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
)

type sim struct {
	t       *testing.T
	app     *web.App
	db      *bun.DB
	cookie  string
	players []*playerDomain.Player
	divs    []*divisionDomain.Division
	events  *bunRepo.EventRepository
	parent  *tournament.Tournament
}

func (s *sim) do(method, path string, form url.Values) (int, string) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Cookie", s.cookie)
	resp, err := s.app.Test(req, -1)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func newSim(t *testing.T) *sim {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	s := &sim{t: t, app: app, db: db, events: bunRepo.NewEventRepository(db)}
	req := httptest.NewRequest("POST", "/admin/login", strings.NewReader("username=admin&password=password"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := app.Test(req, -1)
	if err != nil || len(resp.Cookies()) == 0 {
		t.Fatal("login failed", err)
	}
	s.cookie = resp.Cookies()[0].Name + "=" + resp.Cookies()[0].Value

	ctx := context.Background()
	// The in-memory database is shared by the whole package: free the tables.
	t.Cleanup(func() {
		if _, err := db.NewUpdate().Table("matches").Set("status = 'finished'").Where("status = 'in_progress'").Exec(ctx); err != nil {
			t.Error(err)
		}
	})
	players := bunRepo.NewPlayerRepository(db)
	for i := 0; i < 24; i++ {
		gender := "M"
		if i%3 == 0 {
			gender = "F"
		}
		p := &playerDomain.Player{
			ID: uuid.NewString(), FirstName: fmt.Sprintf("Sim%02d", i), SecondName: "Q", LastName: "Player", Gender: gender, Country: "NIC",
			Birthdate: time.Date(1990+i, 3, 1, 0, 0, 0, 0, time.UTC), SinglesElo: int16(2200 - i*50), DoublesElo: int16(2100 - i*40),
		}
		if err := players.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		s.players = append(s.players, p)
	}
	max := int16(1599)
	s.divs = []*divisionDomain.Division{
		{ID: uuid.NewString(), Name: "Sim First", MinElo: 1600, Color: "#fff", DisplayOrder: 1, Gender: "both"},
		{ID: uuid.NewString(), Name: "Sim Second", MinElo: 0, MaxElo: &max, Color: "#000", DisplayOrder: 2, Gender: "both"},
	}
	divRepo := bunRepo.NewDivisionRepository(db)
	for _, d := range s.divs {
		if err := divRepo.Save(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	s.parent, err = tournament.NewTournament(uuid.NewString(), "Sim Championship "+uuid.NewString()[:6], []string{s.divs[0].ID, s.divs[1].ID}, false, start, start.Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	s.parent.NumTables = 4
	if err := bunRepo.NewTournamentRepository(db, s.events).Save(ctx, s.parent); err != nil {
		t.Fatal(err)
	}
	return s
}

type scenario struct {
	name, kind, format string
	players, groups    int
	pass, losers       int
	extra, fill        int
	brackets           int
	third, skipElo     bool
	split              bool // classify into the tournament's divisions
	teamFormat         string
}

func (s *sim) create(sc scenario) *event.Event {
	var ids []string
	for _, p := range s.players[:sc.players] {
		ids = append(ids, p.ID)
	}
	uc := eventApp.NewCreateTournamentUseCase(s.events, bunRepo.NewPlayerRepository(s.db))
	now := time.Now()
	e, err := uc.Execute(context.Background(), eventApp.CreateEventCommand{
		Name: sc.name, Type: sc.kind, Format: sc.format, Category: "open",
		StartDate: now.Format("2006-01-02"), EndDate: now.Add(48 * time.Hour).Format("2006-01-02"),
		ParticipantIDs: ids, GroupCount: sc.groups, GroupPassCount: sc.pass, LosersGroupPassCount: sc.losers,
		BestExtraQualifiers: sc.extra, KnockoutFillSize: sc.fill, KnockoutBracketsCount: sc.brackets,
		HasThirdPlaceMatch: sc.third, SkipElo: sc.skipElo, TournamentID: &s.parent.ID, NumTables: 4, TeamFormat: sc.teamFormat,
	})
	if err != nil {
		s.t.Fatalf("%s: %v", sc.name, err)
	}
	if sc.split {
		if _, err := s.db.NewUpdate().Table("events").Set("skip_division_split = ?", false).Where("id = ?", e.ID).Exec(context.Background()); err != nil {
			s.t.Fatal(err)
		}
	}
	if sc.kind == "teams" || sc.kind == "doubles" {
		size := 2
		if sc.kind == "teams" {
			size = 3
		}
		for i := 0; i+size <= sc.players; i += size {
			s.do("POST", "/events/"+e.ID+"/teams", url.Values{"name": {fmt.Sprintf("Squad %d", i/size)}, "playerIds": ids[i : i+size], "playerIds[]": ids[i : i+size]})
		}
	}
	return e
}

type pairing struct{ a, b, stage string }

func pending(b *bracket.Bracket) (out []pairing, startable []string) {
	add := func(p1, p2 *playerDomain.Player, m *event.Match, stage string) {
		if p1 != nil && p2 != nil && p1.ID != p2.ID && (m == nil || m.Status != "finished") {
			out = append(out, pairing{p1.ID, p2.ID, stage})
		}
	}
	for _, d := range b.Divisions {
		for _, m := range d.RoundRobinMatches {
			add(m.Player1, m.Player2, m.Match, m.Stage)
		}
		for _, g := range d.Groups {
			for _, m := range g.Matches {
				add(m.Player1, m.Player2, m.Match, m.Stage)
			}
		}
		for _, k := range d.KnockoutBrackets {
			if !k.Started && d.AllGroupsFinished {
				startable = append(startable, d.ID)
			}
			for _, rounds := range [][]bracket.Round{k.Rounds, k.RoundsLeft, k.RoundsRight, k.RoundsCenter} {
				for _, r := range rounds {
					for _, m := range r.Matches {
						if m.Player1 != nil && m.Player2 != nil {
							add(m.Player1.Player, m.Player2.Player, m.Match, m.Stage)
						}
					}
				}
			}
		}
	}
	return out, startable
}

func (s *sim) pages(e *event.Event) []string {
	t, p := s.parent.ID, s.players[1].ID
	paths := []string{
		"/admin/events/" + e.ID, "/public/events/" + e.ID, "/public/events/" + e.ID + "/tv", "/events/" + e.ID + "/board",
		"/events/" + e.ID + "/board/columns", "/admin/events/" + e.ID + "/edit", "/admin/events/" + e.ID + "/export",
		"/admin/events/" + e.ID + "/export/pdf", "/admin/events/" + e.ID + "/export/pdf?lang=es", "/public/redirect/events/" + e.ID,
		"/admin/tournaments/" + t, "/admin/tournaments/" + t + "/board", "/admin/tournaments/" + t + "/health",
		"/admin/tournaments/" + t + "/health/metrics", "/admin/tournaments/" + t + "/edit", "/tournaments/" + t + "/pdf",
		"/tournaments/" + t + "/public", "/tournaments/" + t + "/tv", "/tournaments/" + t + "/board-columns",
		"/public/tournaments", "/public/events", "/dashboard", "/rankings/singles", "/rankings/doubles", "/rankings/singles?view=divisions",
		"/players/" + p + "/stats", "/players/" + p + "/edit", "/admin/", "/admin/players", "/admin/players/export", "/admin/tournaments", "/admin/divisions",
		"/events/register", "/events/register/" + e.ID, "/public/score/table/1/event/" + e.ID, "/public/score/table/1/tournament/" + t,
		"/divisions/protection", "/sitemap.xml",
	}
	return paths
}

func (s *sim) matchPages(e *event.Event) {
	ev, err := s.events.GetByID(context.Background(), e.ID)
	if err != nil || len(ev.Matches) == 0 {
		return
	}
	for _, m := range []event.Match{ev.Matches[0], ev.Matches[len(ev.Matches)-1]} {
		q := "tournamentId=" + e.ID + "&matchId=" + m.ID + "&stage=" + m.Stage
		if len(m.TeamA) > 0 && len(m.TeamB) > 0 {
			q += "&p1Id=" + m.TeamA[0].ID + "&p2Id=" + m.TeamB[0].ID
		}
		s.do("GET", "/matches/"+m.ID+"/score?"+q, nil)
		s.do("GET", "/public/matches/score/form?"+q, nil)
		s.do("GET", "/public/score/"+m.ID, nil)
		s.do("POST", "/public/score/"+m.ID+"/verify", url.Values{"pin": {"000000"}})
		s.do("POST", "/public/matches/score/update", url.Values{"matchId": {m.ID}, "tournamentId": {e.ID}, "pin": {"000000"}, "scores[]": {"11-1"}})
		s.do("POST", "/matches/"+m.ID+"/start", url.Values{"tournamentId": {e.ID}, "tableNumber": {"1"}, "stage": {m.Stage}})
	}
}

// play enters results for every match the bracket offers until none are left,
// starting knockout stages as groups finish. It returns how many were scored.
func (s *sim) play(e *event.Event) int {
	ctx := context.Background()
	failed := map[pairing]bool{}
	tried := map[pairing]int{}
	scored := 0
	for step := 0; step < 150; step++ {
		ev, err := s.events.GetByID(ctx, e.ID)
		if err != nil {
			s.t.Fatal(err)
		}
		todo, startable := pending(bracket.BuildBracket(ev, s.divs, map[string]string{}))
		for _, div := range startable {
			s.do("POST", "/admin/events/"+e.ID+"/divisions/"+div+"/start-knockout", url.Values{})
		}
		var next *pairing
		for i := range todo {
			if !failed[todo[i]] {
				next = &todo[i]
				break
			}
		}
		if next == nil {
			break
		}
		games := []string{"11-5", "11-7", "11-9"}
		// Longer matches need a fourth game; offer an unfinished pairing again.
		if tried[*next] > 0 {
			games = []string{"11-5", "11-7", "11-9", "11-3"}
		} else if step%2 == 1 {
			games = []string{"5-11", "11-7", "9-11", "8-11"}
		}
		kind := ev.Type
		match, err := bunRepo.NewMatchRepository(s.db, bunRepo.NewPlayerRepository(s.db)).FindOrCreateMatch(ctx, e.ID, next.a, next.b, next.stage, kind)
		if err != nil {
			s.t.Logf("%s: create match: %v", ev.Name, err)
			failed[*next] = true
			continue
		}
		form := url.Values{"tournamentId": {e.ID}, "matchId": {match}, "p1Id": {next.a}, "p2Id": {next.b}, "stage": {next.stage}, "scores[]": games}
		if code, body := s.do("PUT", "/matches/"+match+"/score", form); code >= 400 {
			if len(failed) == 0 {
				s.t.Logf("%s: score rejected: %d %.300s", ev.Name, code, body)
			}
			failed[*next] = true
			continue
		}
		scored++
		tried[*next]++
		failed[*next] = tried[*next] > 1
		if step%7 == 0 {
			s.matchPages(e)
			for _, path := range s.pages(e)[:8] {
				if code, body := s.do("GET", path, nil); code >= 500 {
					s.t.Errorf("%s: GET %s -> %d %.200s", ev.Name, path, code, body)
				}
			}
		}
	}
	return scored
}

func scenarios() []scenario {
	return []scenario{
		{name: "KO nine", kind: "singles", format: "elimination", players: 9, third: true, split: true},
		{name: "KO two tiers", kind: "singles", format: "elimination", players: 13, brackets: 2},
		{name: "League", kind: "singles", format: "round_robin", players: 5, split: true},
		{name: "Groups", kind: "singles", format: "groups_elimination", players: 11, groups: 3, pass: 2, third: true},
		{name: "Groups split", kind: "singles", format: "groups_elimination", players: 18, pass: 2, losers: 1, split: true},
		{name: "Groups fill", kind: "singles", format: "groups_elimination", players: 14, groups: 4, pass: 1, extra: 2, fill: 8, skipElo: true},
		{name: "Multi bracket", kind: "singles", format: "single_division_multiple_brackets", players: 12, groups: 3, pass: 2, brackets: 2, third: true},
		{name: "Double six", kind: "singles", format: "double_elimination", players: 6},
		{name: "Double eleven", kind: "singles", format: "double_elimination", players: 11, third: true},
		{name: "Doubles KO", kind: "doubles", format: "elimination", players: 10},
		{name: "Doubles groups", kind: "doubles", format: "groups_elimination", players: 12, groups: 2, pass: 2},
		{name: "Teams league", kind: "teams", format: "round_robin", players: 12, teamFormat: "olympic"},
		{name: "Teams KO", kind: "teams", format: "elimination", players: 12, teamFormat: "corbillon"},
	}
}

func TestChampionshipSimulation(t *testing.T) {
	s := newSim(t)
	total := 0
	for _, sc := range scenarios() {
		e := s.create(sc)
		for _, path := range s.pages(e) {
			if code, body := s.do("GET", path, nil); code >= 500 {
				t.Errorf("%s before play: GET %s -> %d %.200s", sc.name, path, code, body)
			}
		}
		n := s.play(e)
		t.Logf("%s: %d results", sc.name, n)
		total += n
		if sc.kind == "singles" && n < 3 {
			t.Errorf("%s: only %d results could be entered", sc.name, n)
		}
		s.matchPages(e)
		s.do("POST", "/admin/events/"+e.ID+"/finish", url.Values{})
		s.do("POST", "/admin/events/"+e.ID+"/recalculate-elo", url.Values{})
		for _, path := range s.pages(e) {
			if code, body := s.do("GET", path, nil); code >= 500 {
				t.Errorf("%s after play: GET %s -> %d %.200s", sc.name, path, code, body)
			}
		}
		if ev, err := s.events.GetByID(context.Background(), e.ID); err == nil && len(ev.Matches) > 0 {
			last := ev.Matches[len(ev.Matches)-1]
			s.do("POST", "/matches/"+last.ID+"/reset", url.Values{"tournamentId": {e.ID}})
			s.do("POST", "/matches/finish", url.Values{"matchId": {last.ID}, "winnerTeam": {"B"}})
		}
	}
	if total < 100 {
		t.Errorf("simulation barely ran: %d results", total)
	}
}

// failNth cancels the context of the n-th query, so each database call in a
// request can be made to fail in turn.
type failNth struct{ n, seen atomic.Int64 }

func (f *failNth) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	if n := f.n.Load(); n > 0 && f.seen.Add(1) == n {
		c, cancel := context.WithCancel(ctx)
		cancel()
		return c
	}
	return ctx
}
func (f *failNth) AfterQuery(context.Context, *bun.QueryEvent) {}

// Every page must still answer, without panicking, whichever query fails.
func TestPagesSurviveDatabaseFailures(t *testing.T) {
	s := newSim(t)
	hook := &failNth{}
	s.db.AddQueryHook(hook) //nolint:staticcheck // must hook this db, WithQueryHook returns a copy
	var created []*event.Event
	for _, sc := range []scenario{scenarios()[3], scenarios()[11], scenarios()[4]} {
		e := s.create(sc)
		s.play(e)
		created = append(created, e)
	}
	sweep := func(method, path string, form url.Values) {
		for n := int64(1); n <= 40; n++ {
			hook.seen.Store(0)
			hook.n.Store(n)
			s.do(method, path, form)
			hook.n.Store(0)
			if hook.seen.Load() < n {
				return
			}
		}
	}
	for i, e := range created {
		for _, path := range s.pages(e) {
			if i == 0 || strings.Contains(path, e.ID) {
				sweep("GET", path, nil)
			}
		}
		ev, err := s.events.GetByID(context.Background(), e.ID)
		if err != nil || len(ev.Matches) == 0 {
			t.Fatal("no matches", err)
		}
		m := ev.Matches[0]
		if len(m.TeamA) == 0 || len(m.TeamB) == 0 {
			continue
		}
		q := "tournamentId=" + e.ID + "&matchId=" + m.ID + "&p1Id=" + m.TeamA[0].ID + "&p2Id=" + m.TeamB[0].ID + "&stage=" + m.Stage
		score := url.Values{"tournamentId": {e.ID}, "matchId": {m.ID}, "p1Id": {m.TeamA[0].ID}, "p2Id": {m.TeamB[0].ID}, "stage": {m.Stage}, "scores[]": {"11-2", "11-3", "11-4"}, "winnerTeam": {"A"}}
		sweep("GET", "/matches/"+m.ID+"/score?"+q, nil)
		sweep("GET", "/public/matches/score/form?"+q, nil)
		sweep("GET", "/public/score/"+m.ID, nil)
		sweep("PUT", "/matches/"+m.ID+"/score", score)
		sweep("POST", "/matches/finish", score)
		sweep("POST", "/matches/"+m.ID+"/reset", score)
		sweep("POST", "/matches/"+m.ID+"/start", score)
		sweep("POST", "/public/matches/score/update", score)
		sweep("PUT", "/matches/nil/score", score)
		sweep("POST", "/admin/events/"+e.ID+"/regenerate-seeds", url.Values{})
		sweep("POST", "/admin/events/"+e.ID+"/finish", url.Values{})
		sweep("POST", "/admin/events/"+e.ID+"/recalculate-elo", url.Values{})
		sweep("POST", "/admin/events/"+e.ID+"/toggle-seeding-lock", url.Values{})
		sweep("POST", "/admin/events/"+e.ID+"/groups", url.Values{"name": {"Extra"}, "divisionId": {s.divs[0].ID}})
		sweep("POST", "/admin/events/"+e.ID+"/move-player", url.Values{"playerId": {s.players[0].ID}, "targetGroupId": {uuid.NewString()}})
		sweep("POST", "/admin/events/"+e.ID+"/officials", url.Values{"playerId": {s.players[23].ID}, "role": {"referee"}})
		sweep("DELETE", "/admin/events/"+e.ID+"/officials/"+s.players[23].ID, nil)
		sweep("POST", "/admin/events/"+e.ID+"/participants/elo-before", url.Values{"playerId": {s.players[0].ID}, "singlesElo": {"1500"}, "doublesElo": {"1500"}})
		sweep("DELETE", "/admin/events/"+e.ID+"/participants/"+s.players[2].ID, nil)
		sweep("PUT", "/events/"+e.ID, url.Values{"name": {"Renamed"}, "startDate": {"2026-12-05"}, "endDate": {"2026-12-06"}, "format": {ev.Format}, "type": {ev.Type}, "participantIds[]": {s.players[0].ID, s.players[1].ID, s.players[2].ID, s.players[3].ID}})
		sweep("DELETE", "/events/"+e.ID, nil)
	}
	t1 := s.parent.ID
	sweep("PUT", "/tournaments/"+t1, url.Values{"name": {"Renamed"}, "startDate": {"2026-12-05"}, "endDate": {"2026-12-06"}, "numTables": {"3"}, "divisionIds[]": {s.divs[0].ID}})
	sweep("POST", "/tournaments", url.Values{"name": {"Broken"}, "startDate": {"2026-12-05"}, "endDate": {"2026-12-06"}, "divisionIds[]": {s.divs[0].ID}, "autoSinglesMen": {"on"}, "participant_ids[]": {s.players[1].ID}})
	sweep("DELETE", "/tournaments/"+t1, nil)
	p := s.players[5].ID
	sweep("PUT", "/players/"+p, url.Values{"firstName": {"A"}, "lastName": {"B"}, "birthdate": {"2000-01-01"}, "gender": {"M"}, "country": {"NIC"}})
	sweep("POST", "/players/"+p+"/deactivate", url.Values{})
	sweep("DELETE", "/players/"+p, nil)
}

// A finished knockout shows its champion over the final, and the tournament
// page lists the podium with both thirds.
func TestFinishedEventShowsPodium(t *testing.T) {
	s := newSim(t)
	e := s.create(scenario{name: "Podium KO", kind: "singles", format: "elimination", players: 4})
	s.play(e)
	// The simulation can leave a stray match open, which would block /finish.
	if _, err := s.db.NewUpdate().Table("events").Set("status = ?", event.StatusFinished).Where("id = ?", e.ID).Exec(context.Background()); err != nil {
		t.Fatal(err)
	}

	_, page := s.do("GET", "/tournaments/"+s.parent.ID+"/public", nil)
	for _, want := range []string{"🏆", "🥈"} {
		if !strings.Contains(page, want) {
			t.Errorf("tournament page lacks %q", want)
		}
	}
	if got := strings.Count(page, "🥉"); got != 2 {
		t.Errorf("want both thirds, got %d", got)
	}
	_, bracketPage := s.do("GET", "/public/events/"+e.ID, nil)
	if !strings.Contains(bracketPage, "champion-card") {
		t.Errorf("event page lacks the champion card over the final")
	}
}
