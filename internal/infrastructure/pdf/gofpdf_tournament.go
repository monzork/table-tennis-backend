package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"table-tennis-backend/internal/domain/bracket"
	"time"

	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/player"
	"table-tennis-backend/internal/domain/tournament"

	"github.com/go-pdf/fpdf"
)

func (g *GoFpdfGenerator) GenerateEventReport(e *tournament.Tournament, divs []*division.Division, includeIDPhotos bool, lang string) ([]byte, error) {
	tournamentsList := e.Events

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(15, 52, 15)
	pdf.SetAutoPageBreak(true, 15)

	tr := pdf.UnicodeTranslatorFromDescriptor("")
	imagePath := findHeaderImage()

	pdf.SetHeaderFunc(func() {
		pdf.Image(imagePath, 15, 10, 25, 0, false, "", 0, "")
		pdf.SetY(17)
		pdf.SetX(48)

		text := tr(L(lang, "TABLE TENNIS EVENT - ") + strings.ToUpper(bracket.DisplayName(lang, e.Name)))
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

	// --- 1. COVER PAGE ---
	pdf.AddPage()

	// Date and Summary Info
	pdf.SetTextColor(50, 50, 50)
	pdf.Ln(5)

	pdf.SetFont("Arial", "B", 14)
	pdf.CellFormat(0, 10, tr(L(lang, "REPORT SUMMARY")), "B", 1, "L", false, 0, "")
	pdf.Ln(5)

	pdf.SetFont("Arial", "", 11)
	pdf.CellFormat(60, 8, tr(L(lang, "Date Generated: ")), "", 0, "L", false, 0, "")
	// ponytail: month name stays in English regardless of lang -- Go's time
	// formatting has no built-in locale support; translating it would need a
	// small day/month-name lookup table of its own. Add one if this
	// actually confuses a Spanish-reading user.
	pdf.CellFormat(0, 8, time.Now().Format("January 02, 2006 at 15:04 PM"), "", 1, "L", false, 0, "")

	pdf.CellFormat(60, 8, tr(L(lang, "Total Sub-Events: ")), "", 0, "L", false, 0, "")
	pdf.CellFormat(0, 8, tr(fmt.Sprintf(L(lang, "%d Events"), len(tournamentsList))), "", 1, "L", false, 0, "")

	for _, t := range tournamentsList {
		BuildTournamentPdfContent(pdf, t, divs, tr, lang)
	}

	// --- APPENDIX: PLAYER ID PHOTOS ---
	if includeIDPhotos {
		var allParticipants []*player.Player
		for _, t := range tournamentsList {
			allParticipants = append(allParticipants, t.Participants...)
		}
		appendIDPhotos(pdf, allParticipants, g.photoDownloader, tr, lang)
	}

	var buf bytes.Buffer
	err := pdf.Output(&buf)
	if err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}
