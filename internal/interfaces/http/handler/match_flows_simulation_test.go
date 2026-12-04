package handler_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
)

// The table-side flows: calling a match to a table, scoring it from the QR
// pages with its PIN, forfeits, and team line-ups.
func TestMatchTableAndPublicFlows(t *testing.T) {
	s := newSim(t)
	ctx := context.Background()
	matches := bunRepo.NewMatchRepository(s.db, bunRepo.NewPlayerRepository(s.db))
	all := scenarios()
	for _, sc := range []scenario{all[3], all[0], all[9], all[11]} {
		sc.name += " flows"
		e := s.create(sc)
		ev, err := s.events.GetByID(ctx, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		type pair struct{ a, b string }
		var pairs []pair
		stage := "group"
		if sc.kind == "teams" || sc.kind == "doubles" {
			for i := 0; i+1 < len(ev.Teams); i += 2 {
				pairs = append(pairs, pair{ev.Teams[i].ID, ev.Teams[i+1].ID})
			}
		}
		if len(pairs) == 0 {
			for i := 0; i+1 < sc.players; i += 2 {
				pairs = append(pairs, pair{s.players[i].ID, s.players[i+1].ID})
			}
		}
		for i, p := range pairs {
			id, err := matches.FindOrCreateMatch(ctx, e.ID, p.a, p.b, stage, sc.kind)
			if err != nil {
				continue
			}
			base := url.Values{"tournamentId": {e.ID}, "matchId": {id}, "p1Id": {p.a}, "p2Id": {p.b}, "stage": {stage}}
			with := func(kv ...string) url.Values {
				v := url.Values{}
				for k, x := range base {
					v[k] = x
				}
				for j := 0; j+1 < len(kv); j += 2 {
					v.Add(kv[j], kv[j+1])
				}
				return v
			}
			q := base.Encode()
			table := "1"
			s.do("POST", "/matches/"+id+"/start", with("tableNumber", table))
			s.do("POST", "/public/matches/start", with("tableNumber", "2", "refereeId", s.players[23].ID))
			s.do("GET", "/public/score/table/1/event/"+e.ID, nil)
			s.do("GET", "/public/score/table/1/tournament/"+s.parent.ID, nil)
			model, err := matches.GetModelByID(ctx, uuid.MustParse(id))
			if err != nil {
				t.Fatal(err)
			}
			s.do("GET", "/public/score/"+id+"?pin="+model.Pin, nil)
			s.do("POST", "/public/score/"+id+"/verify", url.Values{"pin": {model.Pin}})
			s.do("GET", "/matches/"+id+"/score?"+q+"&bestOf=7", nil)
			s.do("GET", "/public/matches/score/form?"+q+"&pin="+model.Pin, nil)

			squads := with("action", "update_squads", "squad_a_p1", s.players[0].ID, "squad_a_p2", s.players[1].ID, "squad_a_p3", s.players[2].ID,
				"squad_b_p1", s.players[3].ID, "squad_b_p2", s.players[4].ID, "squad_b_p3", s.players[5].ID, "tableNumber", "3")
			if sc.kind == "teams" {
				s.do("PUT", "/matches/"+id+"/score", squads)
				s.do("POST", "/public/matches/score/update", squads)
				subs, err := matches.GetSubMatches(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				for _, sub := range subs {
					v := with("scores[]", "11-4", "scores[]", "11-5", "scores[]", "11-6")
					v.Set("matchId", sub.ID)
					s.do("GET", "/matches/"+sub.ID+"/score?"+v.Encode(), nil)
					s.do("PUT", "/matches/"+sub.ID+"/score", v)
					s.do("POST", "/public/matches/score/update", v)
				}
				s.do("GET", "/matches/"+id+"/score?"+q, nil)
				s.do("GET", "/public/matches/score/form?"+q, nil)
			}

			// Split score boxes, a busy table, then one way of ending each match.
			split := with("pin", model.Pin, "refereeId", s.players[23].ID, "tableNumber", "1",
				"scores[]_a", "11", "scores[]_a", "11", "scores[]_a", "", "scores[]_b", "7", "scores[]_b", "9", "scores[]_b", "")
			s.do("POST", "/public/matches/score/update", split)
			s.do("PUT", "/matches/"+id+"/score", split)
			switch i % 4 {
			case 0:
				s.do("PUT", "/matches/"+id+"/score", with("walkover", "A"))
			case 1:
				s.do("PUT", "/matches/"+id+"/score", with("doubleForfeit", "true"))
			case 2:
				s.do("POST", "/public/matches/score/update", with("pin", model.Pin, "forfeit", "true", "scores[]", "11-0", "scores[]", "11-0", "scores[]", "11-0"))
			default:
				s.do("PUT", "/matches/"+id+"/score", with("forfeit", "true", "scores[]", "0-11", "scores[]", "0-11", "scores[]", "0-11"))
			}
			s.do("GET", "/public/score/"+id, nil)
			s.do("GET", "/matches/"+id+"/score?"+q, nil)
			s.do("POST", "/matches/"+id+"/reset", base)
		}
		if code, body := s.do("GET", "/admin/events/"+e.ID, nil); code >= 500 {
			t.Errorf("%s: %d %.200s", sc.name, code, body)
		}
	}
	// Requests that name nothing real are answered, not crashed on.
	for _, bad := range []string{"nil", "not-a-uuid", uuid.NewString()} {
		for _, path := range []string{"/public/score/" + bad, "/matches/" + bad + "/score"} {
			s.do("GET", path, nil)
		}
		s.do("POST", "/public/score/"+bad+"/verify", url.Values{"pin": {"1"}})
		s.do("POST", "/public/matches/score/update", url.Values{"matchId": {bad}})
		s.do("POST", "/matches/"+bad+"/start", url.Values{})
		s.do("POST", "/matches/"+bad+"/reset", url.Values{})
		s.do("POST", "/matches/"+bad+"/confirm-proposal", url.Values{})
		s.do("POST", "/matches/finish", url.Values{"matchId": {bad}})
	}
	if code, _ := s.do("GET", "/public/score/table/x/event/"+uuid.NewString(), nil); code >= 500 {
		t.Errorf("bad table: %d", code)
	}
	if !strings.HasPrefix(s.cookie, "session_id=") {
		t.Error("lost the session")
	}
}
