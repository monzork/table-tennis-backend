package handler

import (
	"net/http/httptest"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"

	eventdomain "table-tennis-backend/internal/domain/event"
)

func TestBuildBoardCards(t *testing.T) {
	tourney := &eventdomain.Event{
		Format: "elimination",
	}
	scheduled, inProgress, finished := BuildBoardCards(tourney, nil)
	if len(scheduled) != 0 || len(inProgress) != 0 || len(finished) != 0 {
		t.Errorf("expected empty slices for empty event")
	}
}

func TestSquadFromForm(t *testing.T) {
	app := web.New()
	var got [4]string
	app.Post("/", func(c *web.Ctx) error {
		got = squadFromForm(c, "a")
		return nil
	})
	req := httptest.NewRequest("POST", "/", strings.NewReader("squad_a_p1=x&squad_a_p2=y&squad_b_p1=z"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if _, err := app.Test(req); err != nil {
		t.Fatal(err)
	}
	if got != [4]string{"x", "y", "", ""} {
		t.Fatalf("got %v", got)
	}
}
