package handler_test

import (
	"os"
	"strings"
	"testing"

	"table-tennis-backend/internal/interfaces/http/handler"
)

func TestAssetURLChangesWithTheFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("static/css", 0o755); err != nil {
		t.Fatal(err)
	}
	if got := handler.AssetURL("css/missing.css"); got != "/static/css/missing.css" {
		t.Errorf("a missing file keeps its plain URL, got %q", got)
	}
	os.WriteFile("static/css/a.css", []byte("a"), 0o644)
	v1 := handler.AssetURL("css/a.css")
	if !strings.HasPrefix(v1, "/static/css/a.css?v=") {
		t.Fatalf("got %q", v1)
	}
	os.WriteFile("static/css/a.css", []byte("changed"), 0o644)
	if v2 := handler.AssetURL("css/a.css"); v2 == v1 {
		t.Errorf("a changed file must get a new URL, both %q", v1)
	}
}
