package event

import (
	"slices"
	"strings"
	"time"
)

// FinishedLimit is how many finished matches a board lists until asked for all.
const FinishedLimit = 10

// BoardFilter narrows the cards on a board. The zero value shows them all.
type BoardFilter struct {
	Query                         string
	Divisions, Categories, Stages []string
	Table                         int  // only matches on this table; 0 for any
	FreeOnly                      bool // only matches whose players are both free to play
	ShowAll                       bool // list every finished match, not just the latest
}

// Narrowing reports whether any filter besides the finished-list size is set.
func (f BoardFilter) Narrowing() bool {
	return f.Query != "" || len(f.Divisions) > 0 || len(f.Categories) > 0 || len(f.Stages) > 0 || f.Table > 0 || f.FreeOnly
}

// Match reports whether the card passes every set filter.
func (f BoardFilter) Match(c BoardCard) bool {
	if q := strings.ToLower(f.Query); q != "" &&
		!strings.Contains(strings.ToLower(c.PlayerAName), q) &&
		!strings.Contains(strings.ToLower(c.PlayerBName), q) &&
		!strings.Contains(strings.ToLower(c.GroupName), q) {
		return false
	}
	switch {
	case len(f.Divisions) > 0 && !slices.Contains(f.Divisions, c.DivisionName),
		len(f.Categories) > 0 && !slices.Contains(f.Categories, c.Category),
		len(f.Stages) > 0 && !slices.Contains(f.Stages, c.Stage),
		f.Table > 0 && (c.TableNumber == nil || *c.TableNumber != f.Table),
		f.FreeOnly && (c.P1InMatch || c.P2InMatch):
		return false
	}
	return true
}

// Filter keeps the cards that pass, in their order.
func (f BoardFilter) Filter(cards []BoardCard) []BoardCard {
	if !f.Narrowing() {
		return cards
	}
	var out []BoardCard
	for _, c := range cards {
		if f.Match(c) {
			out = append(out, c)
		}
	}
	return out
}

// Recent lists finished cards latest first. It stops at FinishedLimit unless
// ShowAll is set or the board is being narrowed, when every hit matters.
func (f BoardFilter) Recent(finished []BoardCard) []BoardCard {
	out := slices.Clone(finished)
	slices.SortStableFunc(out, func(a, b BoardCard) int { return compareTimesDesc(a.UpdatedAt, b.UpdatedAt) })
	if !f.ShowAll && !f.Narrowing() && len(out) > FinishedLimit {
		out = out[:FinishedLimit]
	}
	return out
}

// compareTimesDesc orders later times first and missing ones last.
func compareTimesDesc(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return b.Compare(*a)
}
