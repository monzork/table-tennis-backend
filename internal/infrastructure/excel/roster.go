// Package excel writes .xlsx documents.
package excel

import (
	"strings"

	"table-tennis-backend/internal/domain/player"

	"github.com/xuri/excelize/v2"
)

// RosterExporter writes one worksheet per gender. It carries no contact or
// identity data, so the file is safe to pass on to clubs.
type RosterExporter struct{}

var sheetNames = map[string]string{"M": "Male", "F": "Female"}

func (RosterExporter) Export(rosters []player.Roster) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}

	for i, roster := range rosters {
		sheet := sheetNames[roster.Gender]
		if i == 0 {
			err = f.SetSheetName("Sheet1", sheet)
		} else {
			_, err = f.NewSheet(sheet)
		}
		if err != nil {
			return nil, err
		}

		rows := [][]any{{"Rank", "Player", "Singles Elo", "Doubles Elo", "Department", "Inactive"}}
		for _, e := range roster.Entries {
			p := e.Player
			inactive := ""
			if p.Inactive {
				inactive = "yes"
			}
			name := strings.TrimSpace(p.FirstNameWithSecond() + " " + p.LastNameWithSecond())
			rows = append(rows, []any{e.Rank, name, int(p.SinglesElo), int(p.DoublesElo), p.Department, inactive})
		}
		for n, row := range rows {
			cell, err := excelize.CoordinatesToCellName(1, n+1)
			if err != nil {
				return nil, err
			}
			if err := f.SetSheetRow(sheet, cell, &row); err != nil {
				return nil, err
			}
		}
		if err := f.SetCellStyle(sheet, "A1", "F1", bold); err != nil {
			return nil, err
		}
		if err := f.SetColWidth(sheet, "B", "B", 40); err != nil {
			return nil, err
		}
		if err := f.SetColWidth(sheet, "C", "E", 16); err != nil {
			return nil, err
		}
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
