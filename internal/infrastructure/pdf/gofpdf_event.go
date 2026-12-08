package pdf

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"table-tennis-backend/internal/domain/bracket"

	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"github.com/go-pdf/fpdf"
)

// PhotoDownloader fetches an uploaded file's raw bytes by its storage object
// path. Satisfied by internal/infrastructure/storage.SupabaseStorage.
type PhotoDownloader interface {
	Download(ctx context.Context, path string) ([]byte, error)
}

type GoFpdfGenerator struct {
	photoDownloader PhotoDownloader
}

func NewGoFpdfGenerator() *GoFpdfGenerator {
	return &GoFpdfGenerator{}
}

// WithPhotoDownloader enables appending each player's cédula de identidad
// photos to the tournament report. Without it (e.g. Supabase isn't
// configured), reports generate exactly as before, just without that
// section — same optional-wiring pattern as PlayerHandler.WithUploader.
func (g *GoFpdfGenerator) WithPhotoDownloader(d PhotoDownloader) *GoFpdfGenerator {
	g.photoDownloader = d
	return g
}

func (g *GoFpdfGenerator) GenerateTournamentReport(t *event.Event, divs []*division.Division, lang string) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(15, 52, 15)
	pdf.SetAutoPageBreak(true, 15)

	// Build player bib/dorsal number map
	playerNumberMap := make(map[string]int)
	var mens, womens []*player.Player
	for _, p := range t.Participants {
		if p.Gender == "M" {
			mens = append(mens, p)
		} else {
			womens = append(womens, p)
		}
	}
	for i, p := range mens {
		playerNumberMap[p.ID] = 101 + i
	}
	for i, p := range womens {
		playerNumberMap[p.ID] = 301 + i
	}

	tr := pdf.UnicodeTranslatorFromDescriptor("")

	// Locate header image dynamically so that tests run from subdirectories can find it.
	imagePath := findHeaderImage()

	// Header setup: printed on every page
	pdf.SetHeaderFunc(func() {
		pdf.Image(imagePath, 15, 10, 25, 0, false, "", 0, "")
		pdf.SetY(17)
		pdf.SetX(48)

		text := tr(L(lang, "TABLE TENNIS TOURNAMENT - ") + strings.ToUpper(bracket.DisplayName(lang, t.Name)))
		w, _ := pdf.GetPageSize()
		maxWidth := w - 48 - 15

		fontSize := 14.0
		pdf.SetFont("Arial", "B", fontSize)
		for pdf.GetStringWidth(text) > maxWidth && fontSize > 8.0 {
			fontSize -= 0.5
			pdf.SetFont("Arial", "B", fontSize)
		}

		pdf.CellFormat(0, 10, text, "", 1, "L", false, 0, "")
		pdf.SetDrawColor(200, 200, 200)
		w, _ = pdf.GetPageSize()
		pdf.Line(15, 45, w-15, 45)
		pdf.SetY(52)
	})

	// Build Content
	BuildTournamentPdfContent(pdf, t, divs, tr, lang)

	var buf bytes.Buffer
	err := pdf.Output(&buf)
	if err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func getTournamentStageHeader(stage string) string {
	switch stage {
	case "group":
		return "Group Stage"
	case "r32":
		return "Round of 32"
	case "r16":
		return "Round of 16"
	case "quarterfinal":
		return "Quarter-Finals"
	case "semifinal":
		return "Semi-Finals"
	case "final":
		return "Final"
	default:
		return strings.ToUpper(stage)
	}
}

func truncateStr(s string, max int) string {
	runes := []rune(s)
	if len(runes) > max {
		return string(runes[:max])
	}
	return s
}

func findHeaderImage() string {
	dir, err := os.Getwd()
	if err != nil {
		return "open_tdm.jpeg"
	}
	for {
		target := filepath.Join(dir, "open_tdm.jpeg")
		if _, err := os.Stat(target); err == nil {
			return target
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "open_tdm.jpeg"
}

func GetDivisionPlaces(t *event.Event, divisionPlayers []*player.Player) (first, second string, thirds []string) {
	if t.Status != event.StatusFinished {
		return "", "", nil
	}

	// Match.DivisionID is unreliable for scoping to this division: it's
	// blank on many historical final/semifinal/group rows (never backfilled
	// when division tagging was added), and can still carry a stale legacy
	// gender-agnostic ID even when populated. Since every match's actual
	// participants are known, membership in divisionPlayers is the robust
	// signal -- it works whether this event covers one division (the common
	// case, where it's simply every match) or several (an "Open" event,
	// where it still correctly scopes by who's playing).
	inDivision := make(map[string]bool, len(divisionPlayers))
	for _, p := range divisionPlayers {
		if p != nil {
			inDivision[p.ID] = true
		}
	}
	matchInDivision := func(m *event.Match) bool {
		return len(m.TeamA) > 0 && len(m.TeamB) > 0 && inDivision[m.TeamA[0].ID] && inDivision[m.TeamB[0].ID]
	}

	if t.Format == "elimination" || t.Format == "groups_elimination" {
		// 1st and 2nd Place: Final Match for this division
		var finalMatch *event.Match
		for i := range t.Matches {
			m := &t.Matches[i]
			if m.Stage == "final" && m.Status == event.StatusFinished && m.TeamMatchID == nil && matchInDivision(m) {
				finalMatch = m
				break
			}
		}
		if finalMatch != nil && finalMatch.WinnerTeam != "" {
			if finalMatch.WinnerTeam == "A" {
				first = event.GetTeamDisplayName(finalMatch.TeamA, t.Type)
				second = event.GetTeamDisplayName(finalMatch.TeamB, t.Type)
			} else {
				first = event.GetTeamDisplayName(finalMatch.TeamB, t.Type)
				second = event.GetTeamDisplayName(finalMatch.TeamA, t.Type)
			}
		}

		// 3rd Places: the semifinal losers for this division
		for i := range t.Matches {
			m := &t.Matches[i]
			if m.Stage == "semifinal" && m.Status == event.StatusFinished && m.TeamMatchID == nil && matchInDivision(m) {
				if m.WinnerTeam == "A" {
					thirds = append(thirds, event.GetTeamDisplayName(m.TeamB, t.Type))
				} else if m.WinnerTeam == "B" {
					thirds = append(thirds, event.GetTeamDisplayName(m.TeamA, t.Type))
				}
			}
		}
	} else if t.Format == "round_robin" {
		if len(divisionPlayers) > 0 {
			// Find matches for this division
			var divMatches []event.Match
			for _, m := range t.Matches {
				if m.TeamMatchID == nil && matchInDivision(&m) {
					divMatches = append(divMatches, m)
				}
			}
			standings := event.BuildStandings(divisionPlayers, divMatches)
			if len(standings) > 0 {
				first = event.GetTeamDisplayName([]*player.Player{standings[0].Player}, t.Type)
			}
			if len(standings) > 1 {
				second = event.GetTeamDisplayName([]*player.Player{standings[1].Player}, t.Type)
			}
			// 3rd and 4th both take a third place.
			for i := 2; i < len(standings) && i < 4; i++ {
				thirds = append(thirds, event.GetTeamDisplayName([]*player.Player{standings[i].Player}, t.Type))
			}
		}
	}

	return first, second, thirds
}
