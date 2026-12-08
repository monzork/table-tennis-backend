package views_test

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"table-tennis-backend/internal/interfaces/http/views"
)

func TestTemplatesDropIndentation(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "page.html"), []byte("<ul>\n    <li>a  b</li>\n\t</ul>"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := views.Templates(dir).Open("/page.html")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := io.ReadAll(f)
	info, statErr := f.Stat()
	if err != nil || statErr != nil || string(got) != "<ul>\n<li>a  b</li>\n</ul>" || info.Size() != int64(len(got)) {
		t.Errorf("got %q (size %v) %v %v", got, info, err, statErr)
	}
	if _, err := views.Templates(dir).Open("/missing.html"); err == nil {
		t.Error("expected an error")
	}
}
