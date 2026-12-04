package storage_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"table-tennis-backend/internal/infrastructure/storage"
)

func TestSupabaseStorageDelete(t *testing.T) {
	status, body := 200, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/storage/v1/object/b/id_front/a.jpg" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	defer srv.Close()
	s := storage.NewSupabaseStorage(srv.URL, "k", "b")

	for _, tc := range []struct {
		status int
		body   string
		fails  bool
	}{{200, "", false}, {404, "", false}, {400, `{"error":"not_found"}`, false}, {500, "boom", true}} {
		status, body = tc.status, tc.body
		if err := s.Delete(context.Background(), "id_front/a.jpg"); (err != nil) != tc.fails {
			t.Errorf("%d %q: err = %v", tc.status, tc.body, err)
		}
	}
	if err := s.Delete(context.Background(), ""); err != nil {
		t.Errorf("empty path: %v", err)
	}
	srv.Close()
	if err := s.Delete(context.Background(), "id_front/a.jpg"); err == nil {
		t.Error("expected transport error")
	}
	if err := storage.NewSupabaseStorage("://bad", "k", "b").Delete(context.Background(), "x"); err == nil {
		t.Error("expected bad URL error")
	}
}
