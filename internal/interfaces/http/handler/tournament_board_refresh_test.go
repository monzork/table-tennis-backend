package handler_test

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"

	"github.com/google/uuid"
)

// The board redraws itself after every score, and the table QR buttons must
// keep the tournament they print codes for.
func TestTournamentBoardRefreshKeepsTableQRs(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	id := uuid.New()
	if _, err := db.NewInsert().Model(&bunRepo.TournamentModel{ID: id, Name: "Tables", NumTables: 2}).Exec(context.Background()); err != nil {
		t.Fatalf("seed: %v", err)
	}

	resp, err := app.Test(httptest.NewRequest("GET", "/tournaments/"+id.String()+"/board-columns", nil), -1)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200, got %d %s", resp.StatusCode, body)
	}
	if want := `/admin/qr?table=1&eventId=&tournamentId=` + id.String(); !strings.Contains(string(body), want) {
		t.Errorf("refreshed board lost the tournament on its QR buttons, want %s", want)
	}
}
