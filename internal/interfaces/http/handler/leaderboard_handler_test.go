package handler_test

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"
	"time"

	"table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/application/leaderboard"
	divisionDomain "table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/player"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
	svgchartinfra "table-tennis-backend/internal/infrastructure/svgchart"
	"table-tennis-backend/internal/interfaces/http/handler"
)

func createTestLeaderboardApp(t *testing.T) *web.App {
	db, err := SetupTestDB()
	if err != nil {
		t.Fatalf("failed to setup test db: %v", err)
	}

	ctx := context.Background()
	playerRepo := bunRepo.NewPlayerRepository(db)
	divisionRepo := bunRepo.NewDivisionRepository(db)

	// Seed some divisions
	maxElo1 := int16(2000)
	div1, _ := divisionDomain.NewDivision("div1", "Division A", 1, 1000, &maxElo1, "singles", "#ffffff")
	maxElo2 := int16(999)
	div2, _ := divisionDomain.NewDivision("div2", "Division B", 2, 0, &maxElo2, "singles", "#000000")
	_ = divisionRepo.Save(ctx, div1)
	_ = divisionRepo.Save(ctx, div2)

	// Seed some players
	now := time.Now()
	p1, _ := player.NewPlayer(idgen.Generate(), "Alice", "Smith", now, "M", "USA", "Dept 1", "ID001")
	p1.SinglesElo = 1500
	p1.DoublesElo = 1400
	_ = playerRepo.Save(ctx, p1)

	p2, _ := player.NewPlayer(idgen.Generate(), "Bob", "Jones", now, "M", "MEX", "Dept 2", "ID002")
	p2.SinglesElo = 800
	p2.DoublesElo = 900
	_ = playerRepo.Save(ctx, p2)

	p3, _ := player.NewPlayer(idgen.Generate(), "Carol", "White", now, "F", "USA", "Dept 1", "ID003")
	p3.SinglesElo = 1200
	p3.DoublesElo = 1600
	_ = playerRepo.Save(ctx, p3)

	leaderboardUC := leaderboard.NewGetLeaderboardUseCase(playerRepo)
	divisionUC := division.NewDivisionUseCase(divisionRepo)
	distUC := leaderboard.NewGetDivisionDistributionUseCase(svgchartinfra.NewSVGGenerator())
	eventRepo := bunRepo.NewEventRepository(db)
	rankMovementUC := leaderboard.NewGetRankMovementUseCase(eventRepo)
	lh := handler.NewLeaderboardHandler(leaderboardUC, divisionUC, distUC, rankMovementUC)

	engine := web.NewTemplates(os.DirFS("../templates"), ".html")
	type CountryInfo struct {
		Code string
		Name string
	}
	engine.AddFunc("countries", func() []CountryInfo { return nil })
	engine.AddFunc("add", func(a, b int) int { return a + b })
	engine.AddFunc("mul", func(a, b int) int { return a * b })
	engine.AddFunc("div", func(a, b int) int {
		if b == 0 {
			return 0
		}
		return a / b
	})
	engine.AddFunc("seq", func(n int) []int {
		if n <= 0 {
			return nil
		}
		s := make([]int, n)
		for i := range s {
			s[i] = i + 1
		}
		return s
	})
	engine.AddFunc("dict", func(values ...interface{}) (map[string]interface{}, error) {
		if len(values)%2 != 0 {
			return nil, fmt.Errorf("invalid dict call")
		}
		dict := make(map[string]interface{})
		for i := 0; i < len(values); i += 2 {
			dict[values[i].(string)] = values[i+1]
		}
		return dict, nil
	})
	engine.AddFunc("isNicaragua", func(country string) bool { return false })
	engine.AddFunc("nicaraguaDepartments", func() []string { return nil })
	engine.AddFunc("t", func(tmap map[string]string, key string) string { return key })
	engine.AddFunc("tn", func(_ map[string]string, name string) string { return name })
	engine.AddFunc("cleanPhone", func(phone string) string { return phone })
	engine.AddFunc("safeHTML", func(s string) template.HTML { return template.HTML(s) })
	engine.AddFunc("eventDivision", handler.EventDivisionName)
	engine.AddFunc("asset", handler.AssetURL)
	engine.AddFunc("eloDelta", func(delta *float64) string {
		if delta == nil {
			return ""
		}
		return fmt.Sprintf("%+.0f", *delta)
	})
	engine.AddFunc("rankMovement", handler.RenderRankMovement)
	engine.AddFunc("inactivityLoss", func(rankType string, singles, doubles int16) int16 {
		if rankType == "doubles" {
			return doubles
		}
		return singles
	})
	engine.AddFunc("placementLabel", func(tmap map[string]string, placement *string) string {
		if placement == nil {
			return ""
		}
		return *placement
	})

	app := web.New(web.Config{
		Views:             engine,
		PassLocalsToViews: true,
	})

	app.Use(func(c *web.Ctx) error {
		c.Locals("Lang", "en")
		c.Locals("T", make(map[string]string))
		return c.Next()
	})

	app.Get("/rankings/singles", lh.GetSingles)
	app.Get("/rankings/doubles", lh.GetDoubles)

	return app
}

func TestLeaderboardHandler_GetSingles(t *testing.T) {
	app := createTestLeaderboardApp(t)

	t.Run("GetSingles standard request", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/rankings/singles", nil)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GetSingles HTMX partial request", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/rankings/singles?q=Alice&sort=points_asc", nil)
		req.Header.Set("HX-Request", "true")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GetSingles with division filter", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/rankings/singles?division=Division%20A", nil)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GetSingles with a valid age category filter", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/rankings/singles?age=u13", nil)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GetSingles with an unrecognized age category falls back to open", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/rankings/singles?age=not-a-real-category", nil)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode)
		}
	})
}

func TestLeaderboardHandler_Categories(t *testing.T) {
	app := createTestLeaderboardApp(t)

	routes := []string{
		"/rankings/doubles",
	}

	for _, route := range routes {
		t.Run("GET "+route, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, route, nil)
			resp, err := app.Test(req)
			if err != nil {
				t.Fatalf("unexpected error for %s: %v", route, err)
			}
			if resp.StatusCode != http.StatusOK {
				t.Errorf("%s: expected status 200, got %d", route, resp.StatusCode)
			}
		})
	}
}

func TestLeaderboardHandler_SortingAndFiltering(t *testing.T) {
	app := createTestLeaderboardApp(t)

	testCases := []struct {
		name string
		url  string
	}{
		{"Sort by name asc", "/rankings/singles?sort=name_asc"},
		{"Sort by points asc", "/rankings/singles?sort=points_asc"},
		{"Filter by search query name", "/rankings/singles?q=Alice"},
		{"Filter by search query country", "/rankings/singles?q=USA"},
		{"Filter by search query department", "/rankings/singles?q=Dept%201"},
		{"Doubles with search query", "/rankings/doubles?q=Bob&sort=points_desc"},
		{"Doubles with division filter", "/rankings/doubles?division=Division%20A"},
		{"Singles with unknown division filter", "/rankings/singles?division=NoSuchDivision"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.url, nil)
			resp, err := app.Test(req)
			if err != nil {
				t.Fatalf("unexpected error for %s: %v", tc.name, err)
			}
			if resp.StatusCode != http.StatusOK {
				t.Errorf("%s: expected status 200, got %d", tc.name, resp.StatusCode)
			}
		})
	}
}

func TestLeaderboardHandler_ViewByGender(t *testing.T) {
	app := createTestLeaderboardApp(t)

	testCases := []struct {
		name string
		url  string
	}{
		{"Singles by gender, full page", "/rankings/singles?view=gender"},
		{"Doubles by gender, full page", "/rankings/doubles?view=gender"},
		{"By gender with search query", "/rankings/singles?view=gender&q=Alice"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.url, nil)
			resp, err := app.Test(req)
			if err != nil {
				t.Fatalf("unexpected error for %s: %v", tc.name, err)
			}
			if resp.StatusCode != http.StatusOK {
				t.Errorf("%s: expected status 200, got %d", tc.name, resp.StatusCode)
			}
		})
	}

	t.Run("By gender HTMX partial request", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/rankings/singles?view=gender&sort=points_asc", nil)
		req.Header.Set("HX-Request", "true")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode)
		}
	})
}
