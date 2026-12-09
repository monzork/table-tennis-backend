package handler_test

import (
	"bytes"
	"html/template"
	"os"
	"strings"
	"testing"

	"table-tennis-backend/internal/application/match"
)

// The public and admin team forms share their header, squad selects and
// sub-match list; only the endpoints each one posts to differ.
func TestTeamMatchFormsShareTheirBody(t *testing.T) {
	tpl := template.New("").Funcs(template.FuncMap{
		"t": func(_ map[string]string, key string) string { return key },
		"dict": func(kv ...any) map[string]any {
			m := map[string]any{}
			for i := 0; i+1 < len(kv); i += 2 {
				m[kv[i].(string)] = kv[i+1]
			}
			return m
		},
	})
	for _, f := range []string{
		"admin/partials/team-match-score-form", "public/team-match-score-form",
		"partials/team-match-header", "partials/team-match-squads", "partials/team-match-rubbers",
	} {
		src, err := os.ReadFile("../templates/" + f + ".html")
		if err != nil {
			t.Fatal(err)
		}
		template.Must(tpl.New(f).Parse(string(src)))
	}
	data := map[string]any{
		"T": map[string]string{}, "MatchID": "tie1", "EventID": "ev1", "Stage": "group", "BestOf": 5,
		"TeamFormat": "olympic", "Status": "in_progress",
		"SubMatches": []match.SubMatchVM{
			{ID: "r1", RoundNumber: 1, MatchType: "doubles", Status: "scheduled", TeamAPlayer1ID: "pa", TeamBPlayer1ID: "pb"},
		},
	}
	for name, want := range map[string][]string{
		"admin/partials/team-match-score-form": {`hx-get="/admin/matches/score/form?tournamentId=ev1&matchId=r1`, `hx-target="#score-modal-body"`, "team_form.score_btn"},
		"public/team-match-score-form":         {`hx-get="/public/matches/score/form?tournamentId=ev1&matchId=r1`, `hx-target="#public-score-modal-content"`, "pub_detail.score"},
	} {
		var out bytes.Buffer
		if err := tpl.ExecuteTemplate(&out, name, data); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		html := out.String()
		for _, s := range append(want, "team_form.title_team", `name="squad_a_p1"`, "team_form.sub_matches", "team_form.match") {
			if !strings.Contains(html, s) {
				t.Errorf("%s: missing %q", name, s)
			}
		}
	}
}
