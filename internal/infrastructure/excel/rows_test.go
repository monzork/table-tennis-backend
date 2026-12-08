package excel_test

import (
	"bytes"
	"strings"
	"testing"

	"table-tennis-backend/internal/infrastructure/excel"

	"github.com/xuri/excelize/v2"
)

func TestRows(t *testing.T) {
	f := excelize.NewFile()
	if err := f.SetSheetRow("Sheet1", "A1", &[]string{"first_name", "last_name"}); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := f.Write(&b); err != nil {
		t.Fatal(err)
	}
	rows, err := excel.Rows(&b)
	if err != nil || len(rows) != 1 || rows[0][1] != "last_name" {
		t.Errorf("rows=%v err=%v", rows, err)
	}
	if _, err := excel.Rows(strings.NewReader("not a spreadsheet")); err == nil {
		t.Error("expected an error")
	}
}
