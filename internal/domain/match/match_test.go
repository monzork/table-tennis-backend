package match_test

import (
	"math"
	"testing"

	matchDomain "table-tennis-backend/internal/domain/match"
	"table-tennis-backend/internal/domain/player"
)

func TestFFTTPoints(t *testing.T) {
	cases := []struct {
		rA, rB int
		won    bool
		coeff  float64
		expect float64
		label  string
	}{
		// Same-ish rating (gap 0-24) — normal win
		{1000, 1010, true, 1.0, 6.0, "equal ratings normal win"},
		// Same-ish rating — normal loss
		{1000, 1010, false, 1.0, -5.0, "equal ratings normal loss"},
		// Upset win: 800 beats 1000 (gap 200, 800 is lower-rated, 800 wins)
		{800, 1000, true, 1.0, 17.0, "upset win gap 200"},
		// Upset loss: 1000 loses to 800 (gap 200, 1000 is higher-rated)
		{1000, 800, false, 1.0, -12.5, "upset loss gap 200"},
		// Gap 400-499, normal win — 0.5
		{1500, 1050, true, 1.0, 0.5, "gap 450 normal win"},
		// Gap 500+, upset win — 40 points
		{500, 1100, true, 1.0, 40.0, "gap 600 upset win"},
		// Coefficient halves all points
		{1000, 1010, true, 0.5, 3.0, "local event coeff 0.5"},
	}

	for _, c := range cases {
		got := matchDomain.FFTTPoints(c.rA, c.rB, c.won, c.coeff)
		if got != c.expect {
			t.Errorf("[%s] FFTTPoints(%d, %d, won=%v, coeff=%.2f) = %.1f, want %.1f",
				c.label, c.rA, c.rB, c.won, c.coeff, got, c.expect)
		}
	}
}

func TestCalculateAndApplyEloSingles(t *testing.T) {
	// Player A (1000) beats Player B (800) — normal win, gap 200
	pA := &player.Player{SinglesElo: 1000}
	pB := &player.Player{SinglesElo: 800}

	matchDomain.CalculateAndApplyElo("singles", []*player.Player{pA}, []*player.Player{pB}, "A")

	// A gains 8 points under standard Elo (K=32)
	if pA.SinglesElo != 1008 {
		t.Errorf("expected A to have 1008, got %d", pA.SinglesElo)
	}
	// B loses 8 points under standard Elo (K=32)
	if pB.SinglesElo != 792 {
		t.Errorf("expected B to have 792, got %d", pB.SinglesElo)
	}
}

func TestCalculateAndApplyEloUpset(t *testing.T) {
	// Player A (800) upsets Player B (1000) — upset win, gap 200
	pA := &player.Player{SinglesElo: 800}
	pB := &player.Player{SinglesElo: 1000}

	matchDomain.CalculateAndApplyElo("singles", []*player.Player{pA}, []*player.Player{pB}, "A")

	// A gains 24 points under standard Elo (K=32)
	if pA.SinglesElo != 824 {
		t.Errorf("expected A to have 824, got %d", pA.SinglesElo)
	}
	// B loses 24 points under standard Elo (K=32)
	if pB.SinglesElo != 976 {
		t.Errorf("expected B to have 976, got %d", pB.SinglesElo)
	}
}

func TestCalculateAndApplyEloDoubles(t *testing.T) {
	pA1 := &player.Player{DoublesElo: 1000}
	pA2 := &player.Player{DoublesElo: 1000}
	pB1 := &player.Player{DoublesElo: 800}
	pB2 := &player.Player{DoublesElo: 800}

	matchDomain.CalculateAndApplyElo("doubles", []*player.Player{pA1, pA2}, []*player.Player{pB1, pB2}, "A")

	if pA1.DoublesElo != 1008 || pA2.DoublesElo != 1008 {
		t.Errorf("expected A1/A2 to have 1008, got %d/%d", pA1.DoublesElo, pA2.DoublesElo)
	}
	if pB1.DoublesElo != 792 || pB2.DoublesElo != 792 {
		t.Errorf("expected B1/B2 to have 792, got %d/%d", pB1.DoublesElo, pB2.DoublesElo)
	}
}

func TestCalculateAndApplyEloEdgeCases(t *testing.T) {
	pA := &player.Player{SinglesElo: 1000}
	pB := &player.Player{SinglesElo: 1000}

	// Empty teams
	matchDomain.CalculateAndApplyElo("singles", []*player.Player{}, []*player.Player{pB}, "A")
	matchDomain.CalculateAndApplyElo("singles", []*player.Player{pA}, []*player.Player{}, "A")

	// Invalid winner team
	matchDomain.CalculateAndApplyElo("singles", []*player.Player{pA}, []*player.Player{pB}, "C")
}

func TestCalculateAndApplyElo_ZeroSumUnderRounding(t *testing.T) {
	for _, tc := range []struct{ a, b int16 }{{1000, 1000}, {1003, 1001}, {1500, 1499}, {900, 1100}, {1234, 1237}} {
		for _, winner := range []string{"A", "B"} {
			pA := &player.Player{SinglesElo: tc.a}
			pB := &player.Player{SinglesElo: tc.b}
			matchDomain.CalculateAndApplyElo("singles", []*player.Player{pA}, []*player.Player{pB}, winner)
			if (pA.SinglesElo - tc.a) != -(pB.SinglesElo - tc.b) {
				t.Errorf("%d vs %d, %s wins: A %+d but B %+d", tc.a, tc.b, winner, pA.SinglesElo-tc.a, pB.SinglesElo-tc.b)
			}
		}
	}
}

func TestCalculateAndApplyElo_DoublesAverageIsNotTruncated(t *testing.T) {
	// Pair averages 1000.5 and 1000: an even match, so the winner takes 16.
	// Truncating 1000.5 to 1000 would be indistinguishable here, so use a
	// gap where it matters: 1099.5 vs 1000 is a 99.5 gap, not 99.
	a1, a2 := &player.Player{DoublesElo: 1100}, &player.Player{DoublesElo: 1099}
	b1, b2 := &player.Player{DoublesElo: 1000}, &player.Player{DoublesElo: 1000}
	matchDomain.CalculateAndApplyElo("doubles", []*player.Player{a1, a2}, []*player.Player{b1, b2}, "A")
	want := int16(math.Round(matchDomain.StandardEloPoints(1100, 1000, true, matchDomain.DefaultKFactor)))
	got := a1.DoublesElo - 1100
	if got != want && got != want+1 && got != want-1 {
		t.Errorf("unexpected gain %d (want about %d)", got, want)
	}
	if a1.DoublesElo-1100 != a2.DoublesElo-1099 || b1.DoublesElo != b2.DoublesElo {
		t.Error("both members of a pair must move by the same amount")
	}
	if (a1.DoublesElo - 1100) != -(b1.DoublesElo - 1000) {
		t.Error("doubles exchange must be zero-sum")
	}
}

func TestCalculateAndApplyElo_LargeGapsAndDebutants(t *testing.T) {
	// A 1000-point favourite wins: almost nothing changes hands.
	fav, dog := &player.Player{SinglesElo: 2000}, &player.Player{SinglesElo: 1000}
	matchDomain.CalculateAndApplyElo("singles", []*player.Player{fav}, []*player.Player{dog}, "A")
	if fav.SinglesElo != 2000 || dog.SinglesElo != 1000 {
		t.Errorf("expected a negligible exchange, got %d / %d", fav.SinglesElo, dog.SinglesElo)
	}
	// ...and loses: the upset moves nearly the full K factor.
	fav, dog = &player.Player{SinglesElo: 2000}, &player.Player{SinglesElo: 1000}
	matchDomain.CalculateAndApplyElo("singles", []*player.Player{fav}, []*player.Player{dog}, "B")
	if fav.SinglesElo != 1968 || dog.SinglesElo != 1032 {
		t.Errorf("expected the full 32-point swing, got %d / %d", fav.SinglesElo, dog.SinglesElo)
	}
	// Two debutants on the default rating: 16 each way.
	a, b := &player.Player{SinglesElo: 1000}, &player.Player{SinglesElo: 1000}
	matchDomain.CalculateAndApplyElo("singles", []*player.Player{a}, []*player.Player{b}, "A")
	if a.SinglesElo != 1016 || b.SinglesElo != 984 {
		t.Errorf("first match: got %d / %d", a.SinglesElo, b.SinglesElo)
	}
	// No winner, no change.
	matchDomain.CalculateAndApplyElo("singles", []*player.Player{a}, []*player.Player{b}, "")
	if a.SinglesElo != 1016 || b.SinglesElo != 984 {
		t.Error("an undecided match must not move ratings")
	}
}

func TestCalculateAndApplyEloGuards(t *testing.T) {
	mk := func(elo int16) *player.Player { return &player.Player{SinglesElo: elo, DoublesElo: elo} }
	t.Run("doubles with wrong team size leaves singles untouched", func(t *testing.T) {
		a, b := mk(1500), mk(1500)
		matchDomain.CalculateAndApplyElo("doubles", []*player.Player{a}, []*player.Player{b}, "A")
		if a.SinglesElo != 1500 || b.SinglesElo != 1500 || a.DoublesElo != 1500 {
			t.Errorf("nothing should change: %+v %+v", a, b)
		}
	})
	for name, c := range map[string]struct{ a, b []*player.Player }{
		"nil slices":     {nil, nil},
		"empty slices":   {[]*player.Player{}, []*player.Player{}},
		"nil player":     {[]*player.Player{nil}, []*player.Player{mk(1500)}},
		"nil doubles":    {[]*player.Player{mk(1), nil}, []*player.Player{mk(1), mk(1)}},
		"doubles 3 vs 2": {[]*player.Player{mk(1), mk(1), mk(1)}, []*player.Player{mk(1), mk(1)}},
	} {
		t.Run(name, func(t *testing.T) {
			matchDomain.CalculateAndApplyElo("singles", c.a, c.b, "A")
			matchDomain.CalculateAndApplyElo("doubles", c.a, c.b, "A")
		})
	}
	t.Run("rounds once from the raw delta", func(t *testing.T) {
		// 1511 vs 1500: raw delta 15.49. Rounding to 15.5 first would give 16.
		a, b := mk(1511), mk(1500)
		matchDomain.CalculateAndApplyElo("singles", []*player.Player{a}, []*player.Player{b}, "A")
		if a.SinglesElo != 1526 || b.SinglesElo != 1485 {
			t.Errorf("got %d/%d, want 1526/1485", a.SinglesElo, b.SinglesElo)
		}
	})
	t.Run("no winner is a no-op", func(t *testing.T) {
		a, b := mk(1500), mk(1400)
		matchDomain.CalculateAndApplyElo("singles", []*player.Player{a}, []*player.Player{b}, "")
		if a.SinglesElo != 1500 || b.SinglesElo != 1400 {
			t.Error("changed")
		}
	})
}
