package excel

import (
	"bytes"
	"testing"

	"table-tennis-backend/internal/domain/player"

	"github.com/xuri/excelize/v2"
)

func TestRosterExporter(t *testing.T) {
	data, err := RosterExporter{}.Export(player.Rosters([]*player.Player{
		{FirstName: "Ana", SecondName: "María", LastName: "López", Gender: "F", SinglesElo: 1300, Inactive: true, NationalID: "SECRET"},
		{FirstName: "=1+1", LastName: "X", Gender: "M", SinglesElo: 1500, DoublesElo: 1000, Department: "León"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	women, err := f.GetRows("Female")
	if err != nil || len(women) != 2 || women[1][1] != "Ana María López" || women[1][5] != "yes" {
		t.Fatalf("unexpected female sheet %v %v", women, err)
	}
	men, err := f.GetRows("Male")
	if err != nil || men[1][2] != "1500" || men[1][4] != "León" {
		t.Fatalf("unexpected male sheet %v %v", men, err)
	}
	// A name that looks like a formula stays text.
	if formula, _ := f.GetCellFormula("Male", "B2"); formula != "" {
		t.Errorf("name was written as a formula: %q", formula)
	}
}
