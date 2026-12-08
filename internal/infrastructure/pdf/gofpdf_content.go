package pdf

import (
	"fmt"
	"sort"
	"strings"
	"table-tennis-backend/internal/domain/bracket"
	"time"

	"table-tennis-backend/internal/domain/division"
	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"github.com/go-pdf/fpdf"
)

func getSubMatchAlignments(roundNumber int, teamFormat string) (string, string) {
	if teamFormat == "" {
		teamFormat = "olympic"
	}
	if teamFormat == "olympic" {
		switch roundNumber {
		case 1:
			return "A & B", "X & Y"
		case 2:
			return "C", "Z"
		case 3:
			return "A", "X"
		case 4:
			return "B", "Y"
		case 5:
			return "C", "X"
		}
	} else if teamFormat == "corbillon" {
		switch roundNumber {
		case 1:
			return "A", "X"
		case 2:
			return "B", "Y"
		case 3:
			return "A & B", "X & Y"
		case 4:
			return "A", "Y"
		case 5:
			return "B", "X"
		}
	} else {
		switch roundNumber {
		case 1:
			return "A", "X"
		case 2:
			return "B", "Y"
		case 3:
			return "C", "Z"
		case 4:
			return "A", "Y"
		case 5:
			return "B", "X"
		}
	}
	return "", ""
}

func BuildTournamentPdfContent(pdf *fpdf.Fpdf, t *event.Event, divs []*division.Division, tr func(string) string, lang string) {
	pdf.AddPage()

	// Event Title Block -- shrink the font to fit long event names instead of
	// letting them overflow the bordered cell/page width at a fixed 16pt,
	// same auto-shrink pattern the page header uses.
	titleText := tr(strings.ToUpper(bracket.DisplayName(lang, t.Name)))
	titleFontSize := 16.0
	pdf.SetFont("Arial", "B", titleFontSize)
	w, _ := pdf.GetPageSize()
	maxTitleWidth := w - 15 - 15 - 4 // page width minus L/R margins, minus cell padding
	for pdf.GetStringWidth(titleText) > maxTitleWidth && titleFontSize > 8.0 {
		titleFontSize -= 0.5
		pdf.SetFont("Arial", "B", titleFontSize)
	}
	pdf.SetFillColor(240, 240, 240)
	pdf.CellFormat(0, 12, titleText, "1", 1, "C", true, 0, "")
	pdf.Ln(4)

	// Helpers
	// writeHeader takes the English source text and localizes it itself, so
	// call sites just pass the literal (or fmt.Sprintf template before
	// substitution) as written in code.
	writeHeader := func(text string) {
		pdf.Ln(5)
		pdf.SetFont("Arial", "B", 12)
		pdf.CellFormat(0, 8, tr(L(lang, text)), "", 1, "L", false, 0, "")
		pdf.Ln(3)
	}

	formatPlayerName := func(p *player.Player) string {
		if p == nil {
			return ""
		}
		lastName := strings.TrimSpace(p.LastName)
		if lastName == " (Team)" || lastName == "" {
			return p.FirstName
		}
		return p.FirstName + " " + p.LastName
	}

	loc, _ := time.LoadLocation("America/Managua")
	formatTime := func(tVal time.Time, isDate bool) string {
		if loc != nil {
			tVal = tVal.In(loc)
		}
		if isDate {
			return tVal.Format("02-Jan")
		}
		return tVal.Format("15:04")
	}

	// The legacy gender-agnostic bands (Primera/Segunda/Tercera Division)
	// stay in the DB for old brackets and sort before the gender-specific
	// bands (lower DisplayOrder) -- left in that order, the matching loop
	// below (which greedily claims players by raw Elo, first match wins)
	// would fragment one division's players/standings across a mislabeled
	// legacy bucket ("Tercera") and whatever gendered band was left to catch
	// the remainder. Move every gendered (M/F) band ahead of the "both"
	// bands instead of dropping the "both" ones outright (division.
	// OnlyGendered would leave an event with no gendered coverage at all --
	// e.g. a custom "both"-only division setup -- with nothing to match).
	sort.SliceStable(divs, func(i, j int) bool {
		iGendered := strings.EqualFold(divs[i].Gender, "M") || strings.EqualFold(divs[i].Gender, "F")
		jGendered := strings.EqualFold(divs[j].Gender, "M") || strings.EqualFold(divs[j].Gender, "F")
		return iGendered && !jGendered
	})

	type divisionToCheck struct {
		ID      string
		Name    string
		Players []*player.Player
	}
	var divsToCheck []divisionToCheck

	if t.SkipElo || len(divs) == 0 {
		var pList []*player.Player
		if t.Type == "teams" || t.Type == "doubles" || t.Type == "mixed_doubles" {
			for _, team := range t.Teams {
				avgElo := team.AverageElo(t.Type)
				pList = append(pList, &player.Player{
					ID:         team.ID,
					FirstName:  team.Name,
					LastName:   " (Team)",
					SinglesElo: avgElo,
					DoublesElo: avgElo,
				})
			}
		} else {
			pList = t.Participants
		}
		divsToCheck = append(divsToCheck, divisionToCheck{
			ID:      "",
			Name:    "Open Bracket",
			Players: pList,
		})
	} else {
		// Find players per division. We do snake-style/elo-range mapping like seeding.go
		assigned := make(map[string]bool)
		var units []*player.Player
		if t.Type == "teams" || t.Type == "doubles" || t.Type == "mixed_doubles" {
			for _, team := range t.Teams {
				avgElo := team.AverageElo(t.Type)
				units = append(units, &player.Player{
					ID:         team.ID,
					FirstName:  team.Name,
					LastName:   " (Team)",
					SinglesElo: avgElo,
					DoublesElo: avgElo,
				})
			}
		} else {
			units = make([]*player.Player, len(t.Participants))
			copy(units, t.Participants)
		}

		// Sort by Elo
		sort.Slice(units, func(i, j int) bool {
			if t.Type == "doubles" || t.Type == "mixed_doubles" {
				return units[i].DoublesElo > units[j].DoublesElo
			}
			return units[i].SinglesElo > units[j].SinglesElo
		})

		for _, d := range divs {
			if d.MinElo == 0 && d.MaxElo == nil {
				continue // Skip 'No Division'
			}
			if d.Category != "both" && d.Category != t.Type {
				continue
			}
			var dPlayers []*player.Player
			for _, p := range units {
				if assigned[p.ID] {
					continue
				}
				// A gender-specific band (every band left after
				// division.OnlyGendered above) must not claim the other
				// gender's players just because their Elo happens to fall
				// in its range -- e.g. a women's event's low-Elo players
				// matching "3rd Division (Men)" before ever reaching "2nd
				// Division (Women)", since bands are checked in
				// DisplayOrder and this loop never used to compare gender.
				// p.Gender is empty for the synthetic team/doubles-pair
				// entries built above (a team has no single gender), so the
				// check only applies to real individual players.
				if p.Gender != "" && !d.MatchesGender(p.Gender) {
					continue
				}
				elo := p.DivisionElo()
				if t.Type == "doubles" || t.Type == "mixed_doubles" {
					elo = p.DoublesElo
				}
				if d.InRangeInclusive(elo) {
					dPlayers = append(dPlayers, p)
					assigned[p.ID] = true
				}
			}
			if len(dPlayers) > 0 {
				name := d.Name
				if strings.HasSuffix(strings.ToLower(name), " division") {
					name = name[:len(name)-9]
				}
				divsToCheck = append(divsToCheck, divisionToCheck{
					ID:      d.ID,
					Name:    name,
					Players: dPlayers,
				})
			}
		}

		// Unclassified
		var unassigned []*player.Player
		for _, p := range units {
			if !assigned[p.ID] {
				unassigned = append(unassigned, p)
			}
		}
		if len(unassigned) > 0 {
			divsToCheck = append(divsToCheck, divisionToCheck{
				ID:      "",
				Name:    "Unclassified",
				Players: unassigned,
			})
		}
	}

	// 1. FINAL STANDINGS / PLACINGS
	if t.Status == event.StatusFinished {
		hasPlaces := false
		for _, dt := range divsToCheck {
			f, s, td := GetDivisionPlaces(t, dt.Players)
			if f != "" || s != "" || len(td) > 0 {
				hasPlaces = true
				break
			}
		}

		if hasPlaces {
			writeHeader("FINAL PLACEMENTS")
			for _, dt := range divsToCheck {
				first, second, thirds := GetDivisionPlaces(t, dt.Players)
				if first != "" || second != "" || len(thirds) > 0 {
					pdf.SetFillColor(245, 247, 250) // clean light grey background
					pdf.SetFont("Arial", "B", 10)
					pdf.CellFormat(0, 8, tr("  "+strings.ToUpper(bracket.DisplayName(lang, dt.Name))), "1", 1, "L", true, 0, "")

					pdf.SetFont("Arial", "", 9)
					if first != "" {
						pdf.CellFormat(45, 7, tr(L(lang, "  1st Place (Champion): ")), "1", 0, "L", false, 0, "")
						pdf.SetFont("Arial", "B", 9)
						pdf.CellFormat(0, 7, tr("  "+strings.ToUpper(first)), "1", 1, "L", false, 0, "")
						pdf.SetFont("Arial", "", 9)
					}
					if second != "" {
						pdf.CellFormat(45, 7, tr(L(lang, "  2nd Place: ")), "1", 0, "L", false, 0, "")
						pdf.CellFormat(0, 7, tr("  "+strings.ToUpper(second)), "1", 1, "L", false, 0, "")
					}
					for _, third := range thirds {
						pdf.CellFormat(45, 7, tr(L(lang, "  3rd Place: ")), "1", 0, "L", false, 0, "")
						pdf.CellFormat(0, 7, tr("  "+strings.ToUpper(third)), "1", 1, "L", false, 0, "")
					}
					pdf.Ln(4)
				}
			}
		}
	}

	// 2. PARTICIPANTS LIST (SEPARATED BY DIVISION)
	hasParticipants := false
	for _, dt := range divsToCheck {
		if len(dt.Players) > 0 {
			hasParticipants = true
			break
		}
	}

	if hasParticipants {
		for _, dt := range divsToCheck {
			if len(dt.Players) > 0 {
				pdf.Ln(4)
				writeHeader(fmt.Sprintf(L(lang, "REGISTERED PLAYERS - %s (%d PLAYERS)"), strings.ToUpper(bracket.DisplayName(lang, dt.Name)), len(dt.Players)))

				pdf.SetFont("Arial", "B", 10)
				pdf.CellFormat(25, 8, "Elo", "1", 0, "C", false, 0, "")
				pdf.CellFormat(115, 8, tr(L(lang, "NAME")), "1", 0, "C", false, 0, "")
				pdf.CellFormat(40, 8, tr(L(lang, "DEPARTMENT")), "1", 1, "C", false, 0, "")

				// Sort division players by Elo descending
				sort.Slice(dt.Players, func(i, j int) bool {
					eloI := dt.Players[i].SinglesElo
					eloJ := dt.Players[j].SinglesElo
					if t.Type == "doubles" || t.Type == "mixed_doubles" || t.Type == "teams" {
						eloI = dt.Players[i].DoublesElo
						eloJ = dt.Players[j].DoublesElo
					}
					return eloI > eloJ
				})

				pdf.SetFont("Arial", "", 10)
				for _, p := range dt.Players {
					elo := p.SinglesElo
					if t.Type == "doubles" || t.Type == "mixed_doubles" || t.Type == "teams" {
						elo = p.DoublesElo
					}
					fullName := p.FirstNameWithSecond()
					if strings.TrimSpace(p.LastName) != "(Team)" && strings.TrimSpace(p.LastName) != "" {
						fullName += " " + p.LastNameWithSecond()
					}
					pdf.CellFormat(25, 8, fmt.Sprintf("%d", elo), "1", 0, "C", false, 0, "")
					pdf.CellFormat(115, 8, tr(fullName), "1", 0, "L", false, 0, "")
					pdf.CellFormat(40, 8, tr(p.Department), "1", 1, "C", false, 0, "")
				}
			}
		}
	}

	// 2.5 GROUP STANDINGS / POOLS
	if t.Format == "round_robin" || t.Format == "groups_elimination" {
		// A group's own Name only carries a "DivisionName - " prefix when
		// this event's roster was split across multiple divisions (an
		// "Open"-style event, SkipDivisionSplit=false with a wide Elo
		// range) -- the common case of one event = one homogeneous division
		// creates groups as a bare "Group A" with no prefix, since there's
		// nothing to disambiguate. Falling back to a hardcoded "Open
		// Division" label for that common case is wrong: recover the real
		// division name from divsToCheck (already Elo-matched above) via
		// one of the group's own players instead.
		playerDivName := make(map[string]string, len(t.Participants))
		for _, dt := range divsToCheck {
			for _, p := range dt.Players {
				playerDivName[p.ID] = dt.Name
			}
		}

		type groupStandings struct {
			DivisionName string
			GroupName    string
			Players      []*player.Player
			Standings    []event.PlayerStanding
		}
		var groupStages []groupStandings
		for i := range t.Groups {
			g := &t.Groups[i]
			if !strings.HasSuffix(g.Name, " - Bracket Draw") {
				divName := L(lang, "Open Division")
				grpName := g.Name
				if idx := strings.Index(g.Name, " - "); idx != -1 {
					divName = g.Name[:idx]
					grpName = g.Name[idx+3:]
				} else if len(g.Players) > 0 {
					if dn, ok := playerDivName[g.Players[0].ID]; ok {
						divName = dn
					}
				}
				if grpName == "All Against All" {
					// "All Against All" is the literal English group name
					// OpenBracketSnakeSeeder stores for a single round-robin
					// group (see domain/event/seeding.go) -- same wording
					// already used for this format elsewhere in the app
					// (i18n key admin.event_form.fmt_round_robin).
					grpName = L(lang, "All Against All")
				}
				// Filter matches that are in this group and have valid teams
				var gMatches []event.Match
				for _, m := range t.Matches {
					if m.TeamMatchID != nil {
						continue
					}
					if len(m.TeamA) > 0 && len(m.TeamB) > 0 {
						p1InGroup, p2InGroup := false, false
						for _, gp := range g.Players {
							if gp.ID == m.TeamA[0].ID {
								p1InGroup = true
							}
							if gp.ID == m.TeamB[0].ID {
								p2InGroup = true
							}
						}
						if p1InGroup && p2InGroup && strings.ToLower(m.Stage) == "group" {
							gMatches = append(gMatches, m)
						}
					}
				}
				st := event.BuildStandings(g.Players, gMatches)
				groupStages = append(groupStages, groupStandings{
					DivisionName: divName,
					GroupName:    grpName,
					Players:      g.Players,
					Standings:    st,
				})
			}
		}

		if len(groupStages) > 0 {
			pdf.Ln(8)

			// Large round-robin groups (many teams -> many cross-table columns) don't
			// fit the schedule + matrix + points layout within an A4 portrait page's
			// printable width (~180mm: 210 - 15 left margin - 15 right margin). Switch
			// those specific groups to a landscape page (~267mm printable, fits up to
			// ~15 teams at the normal column width) and, for groups too large even for
			// that, shrink the matrix column width (and its font) so the whole table -
			// including the trailing Sets/Points/Pos columns - still lands on one page
			// instead of running off the right edge.
			curOrientation := "P"
			const (
				portraitPrintableWidth  = 180.0
				landscapePrintableWidth = 267.0
				// Schedule (42) + gap (3) + matrix name col (48) + gap (3) + points cols (8+14+16+8=46)
				fixedTableWidth = 142.0
				defaultColWidth = 8.0
				minColWidth     = 5.0
				// writeHeader's own layout: Ln(5) + cell(8) + Ln(3).
				sectionHeaderHeight = 5.0 + 8.0 + 3.0
			)

			// Keep "TABLAS DE POSICIONES DE GRUPOS" attached to at least the
			// first group's table -- otherwise a header that lands near the
			// bottom of a page (or needs an orientation switch the first
			// group also needs) gets orphaned there while the group it
			// introduces renders on the next page.
			first := groupStages[0]
			firstWantOrientation := "P"
			if fixedTableWidth+float64(len(first.Players))*defaultColWidth > portraitPrintableWidth {
				firstWantOrientation = "L"
			}
			firstReqHeight := 10.0 + float64(len(first.Players)+1)*5.0 + 10.0
			_, pageHeight := pdf.GetPageSize()
			_, _, _, bottomMargin := pdf.GetMargins()
			if firstWantOrientation != curOrientation {
				pdf.AddPageFormat(firstWantOrientation, fpdf.SizeType{Wd: 210, Ht: 297})
				pdf.SetMargins(15, 52, 15)
				curOrientation = firstWantOrientation
			} else if pdf.GetY()+sectionHeaderHeight+firstReqHeight > pageHeight-bottomMargin {
				pdf.AddPage()
			}

			writeHeader("GROUP STANDINGS TABLES")

			for _, gs := range groupStages {
				n := len(gs.Players)
				colW := defaultColWidth
				wantOrientation := "P"
				if fixedTableWidth+float64(n)*colW > portraitPrintableWidth {
					wantOrientation = "L"
				}
				availWidth := portraitPrintableWidth
				if wantOrientation == "L" {
					availWidth = landscapePrintableWidth
				}
				if fixedTableWidth+float64(n)*colW > availWidth {
					colW = (availWidth - fixedTableWidth) / float64(n)
					if colW < minColWidth {
						colW = minColWidth
					}
				}
				matrixFontSize := 7.0
				if colW < 6.5 {
					matrixFontSize = 5.5
				}

				// Title (8) + Ln(2) = 10
				// Header row (5) + n rows (n*5) = (n+1)*5
				// Bottom margin padding (10)
				reqHeight := 10.0 + float64(len(gs.Players)+1)*5.0 + 10.0
				_, pageHeight := pdf.GetPageSize()
				_, _, _, bottomMargin := pdf.GetMargins()

				if wantOrientation != curOrientation {
					pdf.AddPageFormat(wantOrientation, fpdf.SizeType{Wd: 210, Ht: 297})
					pdf.SetMargins(15, 52, 15)
					curOrientation = wantOrientation
				} else if pdf.GetY()+reqHeight > pageHeight-bottomMargin {
					pdf.AddPage()
				}

				pdf.SetFont("Arial", "B", 10)
				pdf.CellFormat(0, 8, tr(strings.ToUpper(bracket.DisplayName(lang, gs.DivisionName))+" - "+strings.ToUpper(bracket.DisplayName(lang, gs.GroupName))), "", 1, "L", false, 0, "")
				pdf.Ln(2)

				// Find matches in this group
				var gMatches []event.Match
				for _, m := range t.Matches {
					if m.TeamMatchID != nil {
						continue
					}
					if len(m.TeamA) > 0 && len(m.TeamB) > 0 {
						p1InGroup, p2InGroup := false, false
						for _, gp := range gs.Players {
							if gp.ID == m.TeamA[0].ID {
								p1InGroup = true
							}
							if gp.ID == m.TeamB[0].ID {
								p2InGroup = true
							}
						}
						if p1InGroup && p2InGroup && strings.ToLower(m.Stage) == "group" {
							gMatches = append(gMatches, m)
						}
					}
				}

				// Build standing map (playerID -> rank)
				standingMap := make(map[string]int)
				for idx, std := range gs.Standings {
					standingMap[std.Player.ID] = idx + 1
				}

				startY := pdf.GetY()

				// --- PART A: Match Schedule (Left, width 42mm) ---
				pdf.SetFont("Arial", "B", 7)
				pdf.SetFillColor(254, 254, 212) // yellow header
				pdf.CellFormat(12, 5, tr(L(lang, "Day")), "1", 0, "C", true, 0, "")
				pdf.CellFormat(11, 5, tr(L(lang, "Time")), "1", 0, "C", true, 0, "")
				pdf.CellFormat(9, 5, tr(L(lang, "Table")), "1", 0, "C", true, 0, "")
				pdf.CellFormat(10, 5, tr(L(lang, "Match")), "1", 1, "C", true, 0, "")

				pdf.SetFont("Arial", "", 7)
				for i := 0; i < len(gs.Players); i++ {
					// Draw up to 6 matches or len(gMatches) rows
					if i < len(gMatches) {
						m := gMatches[i]
						dStr := formatTime(t.StartDate, true)
						tStr := "10:00"
						if m.UpdatedAt != nil {
							dStr = formatTime(*m.UpdatedAt, true)
							tStr = formatTime(*m.UpdatedAt, false)
						}
						tblStr := "-"
						if m.TableNumber != nil {
							tblStr = fmt.Sprintf("%d", *m.TableNumber)
						}

						idxA, idxB := -1, -1
						for idx, gp := range gs.Players {
							if gp.ID == m.TeamA[0].ID {
								idxA = idx + 1
							}
							if gp.ID == m.TeamB[0].ID {
								idxB = idx + 1
							}
						}
						matchIdxStr := fmt.Sprintf("%d-%d", idxA, idxB)

						pdf.SetTextColor(0, 0, 0)
						pdf.CellFormat(12, 5, dStr, "1", 0, "C", false, 0, "")
						pdf.CellFormat(11, 5, tStr, "1", 0, "C", false, 0, "")
						pdf.SetTextColor(30, 80, 220) // blue
						pdf.CellFormat(9, 5, tblStr, "1", 0, "C", false, 0, "")
						pdf.CellFormat(10, 5, matchIdxStr, "1", 1, "C", false, 0, "")
					} else {
						// Empty padding rows to align heights
						pdf.CellFormat(12, 5, "", "1", 0, "C", false, 0, "")
						pdf.CellFormat(11, 5, "", "1", 0, "C", false, 0, "")
						pdf.CellFormat(9, 5, "", "1", 0, "C", false, 0, "")
						pdf.CellFormat(10, 5, "", "1", 1, "C", false, 0, "")
					}
				}
				pdf.SetTextColor(0, 0, 0)

				// --- PART B: Cross-Table Matrix ---
				pdf.SetXY(15+42+3, startY)
				pdf.SetFont("Arial", "B", 7)
				pdf.SetFillColor(254, 254, 212)
				pdf.CellFormat(48, 5, tr("   ")+tr(strings.ToUpper(bracket.DisplayName(lang, gs.GroupName))), "1", 0, "L", true, 0, "")
				pdf.SetFont("Arial", "B", matrixFontSize)
				for col := 1; col <= n; col++ {
					pdf.CellFormat(colW, 5, fmt.Sprintf("%d", col), "1", 0, "C", true, 0, "")
				}
				pdf.Ln(5)

				for rowIdx, p1 := range gs.Players {
					pdf.SetX(15 + 42 + 3)
					// Draw player/team info cell
					startX, currY := pdf.GetXY()
					pdf.CellFormat(48, 5, "", "1", 0, "L", false, 0, "")

					// Draw custom colored texts inside the cell
					pdf.SetXY(startX+2, currY+1)
					pdf.SetFont("Arial", "B", 7)
					pdf.SetTextColor(30, 80, 220) // blue index
					pdf.Text(pdf.GetX(), pdf.GetY()+2.5, fmt.Sprintf("%d", rowIdx+1))

					pdf.SetX(startX + 6)
					pdf.SetTextColor(0, 0, 0) // black name
					pdf.Text(pdf.GetX(), pdf.GetY()+2.5, tr(truncateStr(formatPlayerName(p1), 21)))

					pdf.SetTextColor(0, 0, 0)
					pdf.SetXY(startX+48, currY)

					// Draw columns
					pdf.SetFont("Arial", "", matrixFontSize)
					for colIdx, p2 := range gs.Players {
						if rowIdx == colIdx {
							pdf.SetFillColor(220, 220, 220) // gray diagonal
							pdf.CellFormat(colW, 5, "", "1", 0, "C", true, 0, "")
						} else {
							// Find match between p1 and p2
							var mVal = "-"
							for _, m := range gMatches {
								if (m.TeamA[0].ID == p1.ID && m.TeamB[0].ID == p2.ID) || (m.TeamA[0].ID == p2.ID && m.TeamB[0].ID == p1.ID) {
									if m.Status == event.StatusFinished {
										if m.IsForfeit {
											mVal = "NSP"
										} else if m.TeamA[0].ID == p1.ID {
											mVal = fmt.Sprintf("%d-%d", m.ScoreA(), m.ScoreB())
										} else {
											mVal = fmt.Sprintf("%d-%d", m.ScoreB(), m.ScoreA())
										}
									}
									break
								}
							}
							pdf.CellFormat(colW, 5, mVal, "1", 0, "C", false, 0, "")
						}
					}
					pdf.Ln(5)
				}

				// --- PART C: Points & Positions ---
				pdf.SetXY(15+42+3+48+float64(n)*colW+3, startY)
				pdf.SetFont("Arial", "B", 7)
				pdf.SetFillColor(254, 254, 212)
				pdf.CellFormat(8, 5, tr("Pts"), "1", 0, "C", true, 0, "")
				pdf.CellFormat(14, 5, tr("Sets"), "1", 0, "C", true, 0, "")
				pdf.CellFormat(16, 5, tr(L(lang, "Points")), "1", 0, "C", true, 0, "")
				pdf.CellFormat(8, 5, "Pos.", "1", 1, "C", true, 0, "")

				for _, p := range gs.Players {
					pdf.SetX(15 + 42 + 3 + 48 + float64(n)*colW + 3)

					var wins, losses, setsW, setsL, ptsW, ptsL int
					for _, std := range gs.Standings {
						if std.Player.ID == p.ID {
							wins = std.Wins
							losses = std.Losses
							setsW = std.SetsWon
							setsL = std.SetsLost
							ptsW = std.PointsWon
							ptsL = std.PointsLost
							break
						}
					}
					pts := wins*2 + losses
					posVal := standingMap[p.ID]
					setsStr := fmt.Sprintf("%d/%d", setsW, setsL)
					ptsStr := fmt.Sprintf("%d/%d", ptsW, ptsL)

					pdf.SetFont("Arial", "", 7)
					pdf.CellFormat(8, 5, fmt.Sprintf("%d", pts), "1", 0, "C", false, 0, "")
					pdf.CellFormat(14, 5, setsStr, "1", 0, "C", false, 0, "")
					pdf.CellFormat(16, 5, ptsStr, "1", 0, "C", false, 0, "")
					pdf.SetFont("Arial", "B", 7)
					pdf.CellFormat(8, 5, fmt.Sprintf("%d", posVal), "1", 1, "C", false, 0, "")
				}

				pdf.SetXY(15, startY+float64(n+1)*5+3)
				pdf.Ln(6)
			}

			// No forced switch back to portrait here: every section that
			// draws after this one already starts with its own unconditional
			// AddPageFormat (the visual bracket goes "L" per division, and
			// both stats sections below go "P") -- eagerly adding a portrait
			// page here just to immediately abandon it produced a blank page
			// after every division whose last group table went landscape.
		}
	}

	// 3. GROUP STAGE AND KNOCKOUT TABLES
	var drawMatches []event.Match
	for _, m := range t.Matches {
		if m.TeamMatchID != nil {
			continue
		}
		if strings.ToLower(m.Stage) != "group" {
			drawMatches = append(drawMatches, m)
		}
	}

	// Sort draw matches by stage order
	stagePriority := map[string]int{
		"r32":          1,
		"r16":          2,
		"quarterfinal": 3,
		"semifinal":    4,
		"final":        5,
	}
	sort.Slice(drawMatches, func(i, j int) bool {
		pI := stagePriority[strings.ToLower(drawMatches[i].Stage)]
		pJ := stagePriority[strings.ToLower(drawMatches[j].Stage)]
		if pI == 0 {
			pI = 99
		}
		if pJ == 0 {
			pJ = 99
		}
		if pI != pJ {
			return pI < pJ
		}
		return drawMatches[i].ID < drawMatches[j].ID
	})

	// 3.5 VISUAL BRACKET DRAW
	if t.Format == "elimination" || t.Format == "groups_elimination" {
		type divisionBracket struct {
			Name   string
			Group  *event.Group
			Rounds []pdfRoundView
		}
		var brackets []divisionBracket

		for _, dt := range divsToCheck {
			// 1. Look for saved group
			var savedGroup *event.Group
			for i := range t.Groups {
				g := &t.Groups[i]
				if g.Name == dt.Name+" - Bracket Draw" || g.Name == dt.Name+" - Knockout Seeds" {
					savedGroup = g
					break
				}
			}

			var bracketPlayers []*player.Player
			var ok = false

			if savedGroup != nil {
				bracketPlayers = savedGroup.Players
				ok = true
			} else if t.Format == "groups_elimination" {
				// Try to calculate it dynamically
				// Find round robin groups for this division
				var divRRGroups []*event.Group
				for i := range t.Groups {
					g := &t.Groups[i]
					if strings.Contains(g.Name, "- Knockout Seeds") || strings.Contains(g.Name, " - Bracket Draw") {
						continue
					}
					belongsToDiv := false
					prefix := dt.Name + " - "
					if strings.HasPrefix(g.Name, prefix) {
						belongsToDiv = true
					} else if dt.Name == "Open Bracket" && (strings.HasPrefix(g.Name, "Group ") || strings.HasPrefix(g.Name, "Open Bracket - Group ")) {
						belongsToDiv = true
					} else {
						for _, gp := range g.Players {
							for _, dp := range dt.Players {
								if gp.ID == dp.ID {
									belongsToDiv = true
									break
								}
							}
							if belongsToDiv {
								break
							}
						}
					}
					if belongsToDiv {
						divRRGroups = append(divRRGroups, g)
					}
				}

				// Sort groups by name to keep ordering stable
				sort.Slice(divRRGroups, func(a, b int) bool {
					return divRRGroups[a].Name < divRRGroups[b].Name
				})

				if len(divRRGroups) > 0 {
					// Check if all groups are finished
					allFinished := true
					for _, rg := range divRRGroups {
						if !isGroupFinished(t, rg) {
							allFinished = false
							break
						}
					}

					if allFinished {
						bracketPlayers = getITTFKnockoutSeeds(t, dt.ID, dt.Name, dt.Players, divRRGroups)
						ok = true
					}
				}
			}

			if ok && len(bracketPlayers) > 0 {
				rounds := buildPdfBracketRounds(t, dt.ID, bracketPlayers)
				if len(rounds) > 0 {
					brackets = append(brackets, divisionBracket{
						Name:   dt.Name,
						Group:  savedGroup, // could be nil if virtual, but that's fine
						Rounds: rounds,
					})
				}
			}
		}

		for _, br := range brackets {
			pdf.AddPageFormat("L", fpdf.SizeType{Wd: 210, Ht: 297})
			pdf.SetMargins(15, 52, 15)

			pdf.SetFont("Arial", "B", 12)
			pdf.CellFormat(0, 8, tr(L(lang, "VISUAL BRACKET - ")+strings.ToUpper(bracket.DisplayName(lang, br.Name))), "", 1, "C", false, 0, "")
			pdf.Ln(4)

			w, h := pdf.GetPageSize()
			marginL, marginT, marginR, marginB := 15.0, 52.0, 15.0, 15.0
			printableW := w - marginL - marginR
			printableH := h - marginT - marginB

			rounds := br.Rounds
			numRounds := len(rounds)
			if numRounds == 0 {
				continue
			}

			colW := printableW / float64(numRounds)
			boxW := colW - 8.0
			if boxW > 45.0 {
				boxW = 45.0
			}
			boxH := 12.0

			// Pre-calculate Y centers for all match boxes to avoid overlaps and layout constraints
			centers := make([][]float64, numRounds)
			for r := range rounds {
				centers[r] = make([]float64, len(rounds[r].Matches))
			}

			// Round 0 is spread uniformly
			k0 := len(rounds[0].Matches)
			if k0 == 1 {
				centers[0][0] = marginT + printableH/2
			} else if k0 > 1 {
				spacing := (printableH - boxH) / float64(k0-1)
				for j := 0; j < k0; j++ {
					centers[0][j] = marginT + boxH/2 + float64(j)*spacing
				}
			}

			// Subsequent rounds are calculated as midpoints of their children,
			// using each round's NextIndex to find which previous-round
			// matches actually feed each match here -- not 2*j/2*j+1, since
			// real-match-based pairing can combine non-adjacent slots.
			for r := 1; r < numRounds; r++ {
				feeders := make([][]int, len(rounds[r].Matches))
				for i, nj := range rounds[r-1].NextIndex {
					if nj >= 0 && nj < len(feeders) {
						feeders[nj] = append(feeders[nj], i)
					}
				}
				for j := range rounds[r].Matches {
					if rounds[r].Name == "Champion" {
						centers[r][0] = centers[r-1][0]
						continue
					}
					switch fs := feeders[j]; len(fs) {
					case 2:
						centers[r][j] = (centers[r-1][fs[0]] + centers[r-1][fs[1]]) / 2
					case 1:
						centers[r][j] = centers[r-1][fs[0]]
					default:
						centers[r][j] = marginT + printableH/2
					}
				}

				if rounds[r].Name != "Champion" {
					// minGap must clear boxH by a real margin, not just
					// barely -- a bare +2mm edge gap reads as visually
					// cramped/broken next to the generous spacing everywhere
					// else in the bracket (see the "Segunda" 2nd Division
					// report: real-match pairing crossed R16 boxes 4-7,
					// putting two QF boxes at the same computed midpoint).
					resolveCenterCollisions(centers[r], boxH*1.5)
				}
			}

			// Draw Round Headers
			pdf.SetFont("Arial", "B", 8)
			pdf.SetTextColor(100, 100, 100)
			for r, round := range rounds {
				colStartX := marginL + float64(r)*colW
				textX := colStartX + (colW-boxW)/2
				pdf.Text(textX, marginT-3, tr(bracket.DisplayName(lang, round.Name)))
			}
			pdf.SetTextColor(0, 0, 0)

			getBracketPlayerText := func(sp *pdfMatchSlot) string {
				return strings.ToUpper(bracketSlotText(sp, lang, formatPlayerName))
			}

			for r, round := range rounds {
				colStartX := marginL + float64(r)*colW
				x := colStartX + (colW-boxW)/2
				numMatches := len(round.Matches)

				for j, m := range round.Matches {
					y := centers[r][j] - boxH/2

					if round.Name == "Champion" {
						pdf.SetFillColor(254, 254, 212) // yellow
						pdf.Rect(x, y+boxH/4, boxW, boxH/2, "FD")

						pdf.SetFont("Arial", "B", 6)
						pdf.SetTextColor(0, 0, 0)
						champName := "TBD"
						if m.Player1 != nil && m.Player1.Player != nil {
							champName = strings.ToUpper(formatPlayerName(m.Player1.Player))
						}

						// Print champion text
						pdf.SetTextColor(0, 0, 0) // black name
						pdf.Text(x+2, y+boxH/2+1, tr(truncateStr(champName, 22)))

						continue
					}

					// Draw Player 1 box (top half)
					pdf.SetFillColor(254, 254, 212) // yellow
					pdf.Rect(x, y, boxW, boxH/2, "FD")

					// Draw Player 2 box (bottom half)
					pdf.Rect(x, y+boxH/2, boxW, boxH/2, "FD")

					p1Bold, p2Bold := "", ""
					if m.Match != nil && m.Match.Status == event.StatusFinished {
						if m.Match.WinnerTeam == "A" {
							p1Bold = "B"
						} else if m.Match.WinnerTeam == "B" {
							p2Bold = "B"
						}
					}

					p1Name := getBracketPlayerText(m.Player1)
					p2Name := getBracketPlayerText(m.Player2)

					// Print Player 1 text
					pdf.SetFont("Arial", p1Bold, 6)
					pdf.SetTextColor(0, 0, 0) // black
					pdf.Text(x+2, y+4, tr(truncateStr(p1Name, 22)))

					// Print Player 2 text
					pdf.SetFont("Arial", p2Bold, 6)
					pdf.SetTextColor(0, 0, 0) // black
					pdf.Text(x+2, y+10, tr(truncateStr(p2Name, 22)))
				}

				if r < numRounds-1 {
					nextNumMatches := len(rounds[r+1].Matches)
					if nextNumMatches > 0 {
						// Group this round's match indices by which next-round
						// match they actually feed (round.NextIndex), not
						// positional adjacency -- see groupPdfSlotsByRealMatches:
						// real-match-based pairing can combine non-adjacent
						// slots (e.g. match 0's winner actually played match
						// 3's winner next), so 2*j/2*j+1 would draw the wrong
						// connector lines and mislabel which box a given pair
						// of winners feeds into.
						feederGroups := make(map[int][]int, numMatches)
						for j := 0; j < numMatches; j++ {
							nj := j / 2
							if j < len(round.NextIndex) && round.NextIndex[j] >= 0 {
								nj = round.NextIndex[j]
							}
							feederGroups[nj] = append(feederGroups[nj], j)
						}

						for j := 0; j < numMatches; j++ {
							currentMidY := centers[r][j]
							nextJ := j / 2
							if j < len(round.NextIndex) && round.NextIndex[j] >= 0 {
								nextJ = round.NextIndex[j]
							}
							nextMidY := centers[r+1][nextJ]

							lineX1 := x + boxW
							lineX2 := x + boxW + (colW-boxW)/2

							pdf.SetDrawColor(180, 180, 180)
							pdf.Line(lineX1, currentMidY, lineX2, currentMidY)

							// Print match details above and score below the
							// line -- always, including the round right
							// before the Champion box (the Final itself),
							// which used to have this whole block skipped
							// because the old code nested it inside a check
							// that excluded a next round named "Champion".
							mForDetails := round.Matches[j]
							if mForDetails.Match != nil {
								dStr := formatTime(t.StartDate, true)
								tStr := "16:00"
								if mForDetails.Match.UpdatedAt != nil {
									dStr = formatTime(*mForDetails.Match.UpdatedAt, true)
									tStr = formatTime(*mForDetails.Match.UpdatedAt, false)
								}
								tblStr := ""
								if mForDetails.Match.TableNumber != nil {
									tblStr = fmt.Sprintf(L(lang, " - Table %d"), *mForDetails.Match.TableNumber)
								}
								matchDetails := fmt.Sprintf("%s - %sh%s", dStr, tStr, tblStr)

								pdf.SetFont("Arial", "", 5)
								pdf.SetTextColor(30, 80, 220) // blue
								pdf.Text(lineX1+1, currentMidY-1, tr(matchDetails))

								if mForDetails.Match.Status == event.StatusFinished {
									scoreStr := fmt.Sprintf("(%d-%d)", mForDetails.Match.ScoreA(), mForDetails.Match.ScoreB())
									if mForDetails.Match.IsForfeit {
										scoreStr = "(" + L(lang, "W/O") + ")"
									}
									pdf.SetFont("Arial", "B", 6)
									pdf.SetTextColor(0, 0, 0)
									pdf.Text(lineX1+1, currentMidY+3, tr(scoreStr))
								}

								pdf.SetTextColor(0, 0, 0)

								// Draw the merge/next-box lines once per
								// feeder group (its lowest match index),
								// instead of once per position-adjacent pair.
								group := feederGroups[nextJ]
								if len(group) > 0 && group[0] == j {
									if len(group) == 2 {
										siblingMidY := centers[r][group[1]]
										pdf.Line(lineX2, currentMidY, lineX2, siblingMidY)
									}
									nextColStartX := marginL + float64(r+1)*colW
									nextColBoxX := nextColStartX + (colW-boxW)/2
									pdf.Line(lineX2, nextMidY, nextColBoxX, nextMidY)
								}
							}
						}
					}
				}
			}
		}
	}

	// 5. EVENT METRICS
	if t.Status == event.StatusFinished && t.Metrics != nil {
		pdf.AddPageFormat("P", fpdf.SizeType{Wd: 210, Ht: 297})
		pdf.SetMargins(15, 52, 15)

		writeHeader("TOURNAMENT STATISTICS")

		pdf.SetFont("Arial", "", 10)
		pdf.SetFillColor(245, 247, 250)

		// Create a grid for metrics
		// Row 1
		pdf.CellFormat(60, 8, tr(L(lang, "Total Matches: "))+fmt.Sprintf("%d", t.Metrics.TotalMatchesPlayed), "1", 0, "L", true, 0, "")
		pdf.CellFormat(60, 8, tr(L(lang, "Total Sets: "))+fmt.Sprintf("%d", t.Metrics.TotalSetsPlayed), "1", 0, "L", true, 0, "")
		pdf.CellFormat(60, 8, tr(L(lang, "Total Points: "))+fmt.Sprintf("%d", t.Metrics.TotalPointsScored), "1", 1, "L", true, 0, "")

		// Row 2
		pdf.CellFormat(60, 8, tr(L(lang, "Avg. Points/Match: "))+fmt.Sprintf("%.1f", t.Metrics.AveragePointsPerMatch), "1", 0, "L", false, 0, "")
		pdf.CellFormat(60, 8, tr(L(lang, "Avg. Sets/Match: "))+fmt.Sprintf("%.1f", t.Metrics.AverageSetsPerMatch), "1", 0, "L", false, 0, "")
		pdf.CellFormat(60, 8, tr(L(lang, "Clean Sweeps: "))+fmt.Sprintf("%d", t.Metrics.CleanSweeps), "1", 1, "L", false, 0, "")

		// Row 3
		pdf.CellFormat(90, 8, tr(L(lang, "Deciding Sets: "))+fmt.Sprintf("%d", t.Metrics.DecidingSets), "1", 0, "L", true, 0, "")
		pdf.CellFormat(90, 8, tr(L(lang, "Avg. Starting Elo: "))+fmt.Sprintf("%.1f", t.Metrics.AverageEloAtStart), "1", 1, "L", true, 0, "")

		// Division Metrics
		if len(t.Metrics.DivisionMetrics) > 0 {
			pdf.Ln(4)
			pdf.SetFont("Arial", "B", 9)
			pdf.CellFormat(0, 8, tr(L(lang, "Metrics by Division")), "", 1, "L", false, 0, "")

			pdf.SetFont("Arial", "B", 8)
			pdf.SetFillColor(245, 247, 250)
			pdf.CellFormat(60, 6, tr(L(lang, "Division")), "1", 0, "C", true, 0, "")
			pdf.CellFormat(40, 6, tr(L(lang, "Matches Played")), "1", 0, "C", true, 0, "")
			pdf.CellFormat(40, 6, tr(L(lang, "Avg. Points")), "1", 1, "C", true, 0, "")

			pdf.SetFont("Arial", "", 8)
			for divID, dm := range t.Metrics.DivisionMetrics {
				divName := divID
				if divID == "default" {
					divName = L(lang, "Open")
				} else {
					for _, d := range divs {
						if d.ID == divID {
							divName = d.Name
							break
						}
					}
				}
				pdf.CellFormat(60, 6, tr(strings.ToUpper(bracket.DisplayName(lang, divName))), "1", 0, "L", false, 0, "")
				pdf.CellFormat(40, 6, fmt.Sprintf("%d", dm.TotalMatchesPlayed), "1", 0, "C", false, 0, "")
				pdf.CellFormat(40, 6, fmt.Sprintf("%.1f", dm.AveragePointsPerMatch), "1", 1, "C", false, 0, "")
			}
		}
	}

	// 6. PLAYER STATISTICS (per participant, all stages including knockout)
	if len(t.Participants) > 0 {
		statsByPlayer := event.BuildAllPlayerEventStats(t.Matches)
		snapshotByPlayer := make(map[string]event.ParticipantSnapshot, len(t.ParticipantSnapshots))
		for _, snap := range t.ParticipantSnapshots {
			snapshotByPlayer[snap.PlayerID] = snap
		}
		isDoublesType := t.Type == "doubles" || t.Type == "mixed_doubles" || t.Type == "teams"

		// The bracket section above draws with absolute coordinates and never
		// advances fpdf's page/cursor state, so a still-open landscape
		// bracket page can't be continued onto -- this section needs a fresh
		// portrait page in that case. But when the cursor is already on a
		// portrait page (e.g. right after Tournament Statistics, which does
		// end on one), force a new page only if there's not enough room left
		// for the header and at least one player row -- otherwise let player
		// statistics continue on the same page as tournament statistics.
		pageW, pageH := pdf.GetPageSize()
		if pageW > pageH {
			pdf.AddPageFormat("P", fpdf.SizeType{Wd: 210, Ht: 297})
			pdf.SetMargins(15, 52, 15)
		} else {
			const sectionHeaderHeight = 5.0 + 8.0 + 3.0 // writeHeader: Ln(5) + cell(8) + Ln(3)
			const tableHeaderAndOneRow = 7.0 + 6.0
			_, _, _, bottomMargin := pdf.GetMargins()
			if pdf.GetY()+sectionHeaderHeight+tableHeaderAndOneRow > pageH-bottomMargin {
				pdf.AddPage()
			}
		}

		writeHeader("PLAYER STATISTICS")

		pdf.SetFont("Arial", "B", 8)
		pdf.SetFillColor(245, 247, 250)
		pdf.CellFormat(55, 7, tr(L(lang, "Player")), "1", 0, "L", true, 0, "")
		pdf.CellFormat(20, 7, tr(L(lang, "Pld.")), "1", 0, "C", true, 0, "")
		pdf.CellFormat(20, 7, tr("G-P"), "1", 0, "C", true, 0, "")
		pdf.CellFormat(25, 7, tr("Sets"), "1", 0, "C", true, 0, "")
		pdf.CellFormat(25, 7, tr(L(lang, "Points")), "1", 0, "C", true, 0, "")
		pdf.CellFormat(35, 7, tr("Elo"), "1", 1, "C", true, 0, "")

		pdf.SetFont("Arial", "", 8)
		for _, p := range t.Participants {
			stats := statsByPlayer[p.ID]
			eloStr := "-"
			if snap, ok := snapshotByPlayer[p.ID]; ok {
				before, after := snap.EloBeforeSingles, snap.EloAfterSingles
				if isDoublesType {
					before, after = snap.EloBeforeDoubles, snap.EloAfterDoubles
				}
				if before != nil {
					if after != nil {
						eloStr = fmt.Sprintf("%d -> %d", *before, *after)
					} else {
						eloStr = fmt.Sprintf("%d", *before)
					}
				}
			}

			pdf.CellFormat(55, 6, tr(truncateStr(formatPlayerName(p), 32)), "1", 0, "L", false, 0, "")
			pdf.CellFormat(20, 6, fmt.Sprintf("%d", stats.Played), "1", 0, "C", false, 0, "")
			pdf.CellFormat(20, 6, fmt.Sprintf("%d-%d", stats.Wins, stats.Losses), "1", 0, "C", false, 0, "")
			pdf.CellFormat(25, 6, fmt.Sprintf("%d-%d", stats.SetsWon, stats.SetsLost), "1", 0, "C", false, 0, "")
			pdf.CellFormat(25, 6, fmt.Sprintf("%d-%d", stats.PointsWon, stats.PointsLost), "1", 0, "C", false, 0, "")
			pdf.CellFormat(35, 6, eloStr, "1", 1, "C", false, 0, "")
		}
	}
}
