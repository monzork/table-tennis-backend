package handler

import (
	"net/http/httptest"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"

	tournamentDomain "table-tennis-backend/internal/domain/event"
)

func TestBuildBoardCards(t *testing.T) {
	tourney := &tournamentDomain.Event{
		Format: "elimination",
	}
	scheduled, inProgress, finished := BuildBoardCards(tourney, nil)
	if len(scheduled) != 0 || len(inProgress) != 0 || len(finished) != 0 {
		t.Errorf("expected empty slices for empty event")
	}
}

func TestSquadFromForm(t *testing.T) {
	app := web.New()
	var got []string
	var ok bool
	app.Post("/", func(c *web.Ctx) error {
		got, ok = squadFromForm(c, "a", c.Query("f"))
		return nil
	})
	post := func(q, body string) {
		req := httptest.NewRequest("POST", "/?f="+q, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if _, err := app.Test(req); err != nil {
			t.Fatal(err)
		}
	}
	post("corbillon", "squad_a_p1=x&squad_a_p2=y")
	if !ok || len(got) != 4 {
		t.Fatalf("corbillon needs only players 1 and 2: ok=%v got=%v", ok, got)
	}
	post("olympic", "squad_a_p1=x&squad_a_p2=y")
	if ok {
		t.Fatal("olympic must require player 3")
	}
	post("corbillon", "squad_a_p1=x")
	if ok {
		t.Fatal("corbillon must require player 2")
	}
}
