package handler

import (
	"context"
	"fmt"
	"html/template"
	"log/slog"
	"strings"
	"table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/leaderboard"
	divisionDomain "table-tennis-backend/internal/domain/division"
	eventdomain "table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/interfaces/http/i18n"
	"table-tennis-backend/internal/interfaces/http/web"
	"time"

	"golang.org/x/sync/errgroup"
)

// RenderRankMovement renders the public leaderboard's rank-change indicator
// -- how many places a player has moved, within their own gender, since the
// Elo snapshot before the single most recently finished tournament
// (leaderboard.RankedPlayer.RankDelta). A nil delta (player wasn't in that
// tournament) renders nothing.
func RenderRankMovement(delta *int) template.HTML {
	if delta == nil {
		return ""
	}
	switch {
	case *delta > 0:
		return template.HTML(fmt.Sprintf(`<span class="inline-flex items-center gap-0.5 text-emerald-400 font-bold text-xs whitespace-nowrap"><svg class="w-3 h-3 shrink-0" fill="currentColor" viewBox="0 0 24 24"><path d="M12 4l8 10h-6v6h-4v-6H4z"/></svg>%d</span>`, *delta))
	case *delta < 0:
		return template.HTML(fmt.Sprintf(`<span class="inline-flex items-center gap-0.5 text-red-400 font-bold text-xs whitespace-nowrap"><svg class="w-3 h-3 shrink-0" fill="currentColor" viewBox="0 0 24 24"><path d="M12 20l-8-10h6V4h4v6h6z"/></svg>%d</span>`, -*delta))
	default:
		return template.HTML(`<span class="text-gray-500 text-xs font-bold">–</span>`)
	}
}

type LeaderboardHandler struct {
	getUC             *leaderboard.GetLeaderboardUseCase
	divisionUC        *division.DivisionUseCase
	getDistributionUC *leaderboard.GetDivisionDistributionUseCase
	rankMovementUC    *leaderboard.GetRankMovementUseCase
	// data caches the three reads behind a ranking page for a short while:
	// the page is public and hot, and the reads load every player. It is
	// dropped at once when an event finishes (see invalidateLeaderboard).
	data *event.BoardCache[*rankingData]
}

// rankingData is what a ranking page is built from. It is shared between
// requests, so nothing may change it.
type rankingData struct {
	players     []*player.Player
	divisions   []*divisionDomain.Division
	previousElo map[string]int16
}

const (
	leaderboardCacheKey = "leaderboard"
	leaderboardCacheTTL = 15 * time.Second
)

// invalidateLeaderboard drops every cached ranking; call it after Elo changes.
func invalidateLeaderboard() { event.InvalidateBoards(leaderboardCacheKey) }

func NewLeaderboardHandler(uc *leaderboard.GetLeaderboardUseCase, divUC *division.DivisionUseCase, distUC *leaderboard.GetDivisionDistributionUseCase, rankMovementUC *leaderboard.GetRankMovementUseCase) *LeaderboardHandler {
	return &LeaderboardHandler{getUC: uc, divisionUC: divUC, getDistributionUC: distUC, rankMovementUC: rankMovementUC,
		data: event.NewBoardCacheTTL[*rankingData](leaderboardCacheTTL)}
}

// filterActivePlayers drops inactive players unless showInactive is set,
// mirroring the default (non "show inactive") view of the ranking table
// itself -- used to keep the division-distribution chart's counts
// consistent with the ranking list shown alongside it.
func filterActivePlayers(players []*player.Player, showInactive bool) []*player.Player {
	if showInactive {
		return players
	}
	active := make([]*player.Player, 0, len(players))
	for _, p := range players {
		if !p.Inactive {
			active = append(active, p)
		}
	}
	return active
}

// loadRankingData reads the players, divisions and rank movement together.
func (h *LeaderboardHandler) loadRankingData(ctx context.Context, rankType, ageCategory string) (*rankingData, error) {
	d := &rankingData{}
	eg, egCtx := errgroup.WithContext(ctx)
	eg.Go(func() (err error) { d.players, err = h.getUC.Execute(egCtx, rankType); return })
	eg.Go(func() (err error) { d.divisions, err = h.divisionUC.GetAll(egCtx); return })
	eg.Go(func() error {
		// Rank movement is a nice-to-have indicator, not core ranking data:
		// a failure is logged and the page renders without it.
		var err error
		if d.previousElo, err = h.rankMovementUC.Execute(egCtx, rankType, ageCategory); err != nil {
			slog.Warn("leaderboard: loading rank movement", "err", err)
		}
		return nil
	})
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	return d, nil
}

func (h *LeaderboardHandler) renderRanking(c *web.Ctx, rankType string, title string) error {
	query := c.Query("q")
	divFilter := c.Query("division")
	sortOrder := c.Query("sort", "points_desc")
	view := c.Query("view", "overall")
	showInactive := c.Query("show_inactive") == "1"
	genderFilter := strings.ToUpper(c.Query("gender", "M"))
	if genderFilter != "M" && genderFilter != "F" {
		genderFilter = "M"
	}
	ageCategory := c.Query("age", "open")
	validAgeCategory := false
	for _, ac := range eventdomain.RankedAgeCategories {
		if ageCategory == ac {
			validAgeCategory = true
			break
		}
	}
	if !validAgeCategory {
		ageCategory = "open"
	}

	loaded, err := h.data.Get(leaderboardCacheKey+"|"+rankType+"|"+ageCategory, func() (*rankingData, error) {
		return h.loadRankingData(c.Context(), rankType, ageCategory)
	})
	if err != nil {
		return ErrorHandler(err)
	}
	players, divisions, previousElo := loaded.players, loaded.divisions, loaded.previousElo

	rankingParams := leaderboard.RankingParams{
		RankType:       rankType,
		Query:          query,
		DivisionFilter: divFilter,
		SortOrder:      sortOrder,
		GenderFilter:   genderFilter,
		PreviousElo:    previousElo,
		ShowInactive:   showInactive,
		AgeCategory:    ageCategory,
	}

	var result leaderboard.RankingResult
	if view == "gender" {
		result = leaderboard.BuildGenderRanking(players, divisions, rankingParams)
	} else {
		result = leaderboard.BuildRanking(players, divisions, rankingParams)
	}

	lang := getLang(c)
	tMap := i18n.PrecomputedMaps[lang]
	groups, next := pageRanking(c, result.Groups)

	data := web.Map{
		"Groups":        groups,
		"Next":          next,
		"Type":          title,
		"RankType":      rankType,
		"ActiveTab":     rankType,
		"Query":         query,
		"Division":      divFilter,
		"Sort":          sortOrder,
		"View":          view,
		"ShowInactive":  showInactive,
		"AgeCategory":   ageCategory,
		"AgeCategories": eventdomain.RankedAgeCategories,
		"Gender":        genderFilter,
		"IsDivisional":  result.IsDivisional,
		"Divisions":     divisions,
		"CurrentPath":   c.Path(),
		"T":             tMap,
		"Lang":          lang,
		"Title":         title,
	}

	if c.Get("HX-Request") == "true" && c.Get("HX-Boosted") != "true" {
		// The "load more" row wants rows only, not the table around them.
		if c.QueryInt("page") > 1 {
			return c.Render("partials/rankings-table", data)
		}
		// Fragment responses (search/filter/sort keystrokes) never compute the
		// distribution chart -- it would otherwise be recomputed on every
		// request instead of once per full page load.
		return c.Render("partials/rankings-container", data)
	}

	// The distribution chart only shows the gender-specific bands -- the
	// legacy gender-agnostic bands stay in the DB for existing tournaments'
	// bracket rendering, but are retired from every new-facing display.
	distSVG, _ := h.getDistributionUC.Execute(filterActivePlayers(players, showInactive), divisionDomain.OnlyGendered(divisions), rankType, ageCategory)
	data["DistributionSVG"] = template.HTML(distSVG)

	return c.Render("rankings", data, "layouts/public")
}

func (h *LeaderboardHandler) GetSingles(c *web.Ctx) error {
	return h.renderRanking(c, "singles", "Singles")
}

func (h *LeaderboardHandler) GetDoubles(c *web.Ctx) error {
	return h.renderRanking(c, "doubles", "Doubles")
}
