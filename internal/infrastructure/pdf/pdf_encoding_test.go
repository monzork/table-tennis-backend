package pdf_test

import (
	"bytes"
	"compress/zlib"
	"io"
	"testing"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/tournament"
	"table-tennis-backend/internal/infrastructure/pdf"
)

// The core Arial font is cp1252: any string written without the translator
// reaches the page as raw UTF-8 and prints as "Ã³" and the like.
func TestReportTextIsNotRawUTF8(t *testing.T) {
	tourn := &tournament.Tournament{Name: "Copa Ñandú", Events: []*event.Event{{ID: "e1", Name: "Categoría Niños", Type: "singles"}}}
	out, err := pdf.NewGoFpdfGenerator().GenerateEventReport(tourn, nil, false, "es")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range bytes.Split(out, []byte("stream\n")) {
		r, err := zlib.NewReader(bytes.NewReader(part))
		if err != nil {
			continue
		}
		text, _ := io.ReadAll(r)
		for _, bad := range []string{"ó", "í", "Í", "Ñ", "Ú"} {
			if i := bytes.Index(text, []byte(bad)); i >= 0 {
				t.Errorf("raw UTF-8 %q in page text: %q", bad, text[max(0, i-30):min(len(text), i+10)])
			}
		}
	}
}
