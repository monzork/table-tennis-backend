package handler

import (
	"context"
	"net/http/httptest"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"
	"time"

	"table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/application/leaderboard"
	divisionDomain "table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/player"
	svgchartinfra "table-tennis-backend/internal/infrastructure/svgchart"
)

var distUC = leaderboard.NewGetDivisionDistributionUseCase(svgchartinfra.NewSVGGenerator())

type mockRankMovementRepo struct {
	snapshots map[string]int16
}

func (m *mockRankMovementRepo) GetPreviousEloSnapshots(ctx context.Context, rankType string, ageCategory string) (map[string]int16, error) {
	return m.snapshots, nil
}

var rankMovementUC = leaderboard.NewGetRankMovementUseCase(&mockRankMovementRepo{})

type mockPlayerRepo struct {
	player.Repository
	players []*player.Player
}

func (m *mockPlayerRepo) GetAllSingles(ctx context.Context) ([]*player.Player, error) {
	return m.players, nil
}

func (m *mockPlayerRepo) GetAllDoubles(ctx context.Context) ([]*player.Player, error) {
	return m.players, nil
}

type mockDivisionRepo struct {
	divisionDomain.Repository
	divisions []*divisionDomain.Division
}

func (m *mockDivisionRepo) GetAll(ctx context.Context) ([]*divisionDomain.Division, error) {
	return m.divisions, nil
}

type erroringPlayerRepo struct {
	player.Repository
}

func (m *erroringPlayerRepo) GetAllSingles(ctx context.Context) ([]*player.Player, error) {
	return nil, errPlayerRepo
}
func (m *erroringPlayerRepo) GetAllDoubles(ctx context.Context) ([]*player.Player, error) {
	return nil, errPlayerRepo
}

type erroringDivisionRepo struct {
	divisionDomain.Repository
}

func (m *erroringDivisionRepo) GetAll(ctx context.Context) ([]*divisionDomain.Division, error) {
	return nil, errDivisionRepo
}

var (
	errPlayerRepo   = web.NewError(500, "player repo boom")
	errDivisionRepo = web.NewError(500, "division repo boom")
)

func TestRenderRankMovement(t *testing.T) {
	up, down, same := 3, -2, 0

	cases := []struct {
		name  string
		delta *int
		want  string // substring expected in the rendered HTML, "" for nil delta
	}{
		{"nil delta renders nothing", nil, ""},
		{"positive delta renders up indicator", &up, ">3<"},
		{"negative delta renders down indicator with absolute value", &down, ">2<"},
		{"zero delta renders unchanged dash", &same, "–"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := string(RenderRankMovement(tc.delta))
			if tc.want == "" {
				if got != "" {
					t.Errorf("expected empty output for nil delta, got %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("expected output to contain %q, got %q", tc.want, got)
			}
		})
	}
}

func TestLeaderboardHandler_RenderRanking_Errors(t *testing.T) {
	t.Run("renderRanking player error", func(t *testing.T) {
		h := NewLeaderboardHandler(leaderboard.NewGetLeaderboardUseCase(&erroringPlayerRepo{}), division.NewDivisionUseCase(&mockDivisionRepo{}), distUC, rankMovementUC)
		app := web.New()
		app.Get("/rankings/singles", h.GetSingles)
		req := httptest.NewRequest("GET", "/rankings/singles", nil)
		resp, _ := app.Test(req)
		if resp.StatusCode == web.StatusOK {
			t.Errorf("expected non-200 for player repo error, got %d", resp.StatusCode)
		}
	})

	t.Run("renderRanking division error", func(t *testing.T) {
		h := NewLeaderboardHandler(leaderboard.NewGetLeaderboardUseCase(&mockPlayerRepo{}), division.NewDivisionUseCase(&erroringDivisionRepo{}), distUC, rankMovementUC)
		app := web.New()
		app.Get("/rankings/singles", h.GetSingles)
		req := httptest.NewRequest("GET", "/rankings/singles", nil)
		resp, _ := app.Test(req)
		if resp.StatusCode == web.StatusOK {
			t.Errorf("expected non-200 for division repo error, got %d", resp.StatusCode)
		}
	})
}

func TestFilterActivePlayers(t *testing.T) {
	p1, _ := player.NewPlayer("1", "Alice", "Smith", time.Now(), "F", "USA", "Dept 1", "ID001")
	p2, _ := player.NewPlayer("2", "Bob", "Jones", time.Now(), "M", "MEX", "Dept 2", "ID002")
	p2.Inactive = true

	players := []*player.Player{p1, p2}

	t.Run("excludes inactive players by default", func(t *testing.T) {
		got := filterActivePlayers(players, false)
		if len(got) != 1 || got[0].ID != "1" {
			t.Errorf("expected only active player 1, got %+v", got)
		}
	})

	t.Run("keeps everyone when showInactive is true", func(t *testing.T) {
		got := filterActivePlayers(players, true)
		if len(got) != 2 {
			t.Errorf("expected both players, got %d", len(got))
		}
	})
}

func (m *mockPlayerRepo) Standing(context.Context, string, string) (int, int, error) {
	return 0, 0, nil
}

func (m *erroringPlayerRepo) Standing(context.Context, string, string) (int, int, error) {
	return 0, 0, nil
}
