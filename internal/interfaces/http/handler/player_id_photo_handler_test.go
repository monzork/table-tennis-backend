package handler_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	pdfInfra "table-tennis-backend/internal/infrastructure/pdf"
	"table-tennis-backend/internal/interfaces/http/web"
	"testing"
	"time"

	playerApp "table-tennis-backend/internal/application/player"
	playerDomain "table-tennis-backend/internal/domain/player"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"
	"table-tennis-backend/internal/interfaces/http/handler"

	"github.com/google/uuid"
)

type fakeUploader struct {
	uploaded, deleted []string
	file              []byte
	downloadErr       error
}

func (f *fakeUploader) Upload(_ context.Context, path string, _ io.Reader, ct string) (string, error) {
	f.uploaded = append(f.uploaded, path+" "+ct)
	return path, nil
}
func (f *fakeUploader) Download(context.Context, string) ([]byte, error) {
	return f.file, f.downloadErr
}
func (f *fakeUploader) Delete(_ context.Context, path string) error {
	f.deleted = append(f.deleted, path)
	return errors.New("ignored")
}

type viewLog struct {
	entries []playerDomain.IDAccess
	err     error
}

func (v *viewLog) Record(_ context.Context, e []playerDomain.IDAccess) error {
	v.entries = append(v.entries, e...)
	return v.err
}

func TestPlayerIDPhotoUploadAndView(t *testing.T) {
	_, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	repo := bunRepo.NewPlayerRepository(db)
	up, log := &fakeUploader{}, &viewLog{}
	h := handler.NewPlayerHandler(playerApp.NewRegisterPlayerUseCase(repo), nil, nil, playerApp.NewGetPlayerByIDUseCase(repo), nil, nil, nil, nil, nil, nil, nil).
		WithUploader(up, pdfInfra.SanitizeIDPhoto).WithIDAccessLog(log)
	app := web.New()
	app.Post("/players", h.Register)
	app.Get("/players/:id/id-photo/:side", func(c *web.Ctx) error { c.Locals("AdminUsername", "boss"); return c.Next() }, h.IDPhoto)

	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	post := func(front, back []byte, birthdate string) {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		for k, v := range map[string]string{"firstName": "A", "lastName": "B", "birthdate": birthdate} {
			_ = w.WriteField(k, v)
		}
		for field, data := range map[string][]byte{"id_front": front, "id_back": back} {
			fw, _ := w.CreateFormFile(field, "photo.png")
			_, _ = fw.Write(data)
		}
		_ = w.Close()
		req := httptest.NewRequest("POST", "/players", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		if _, err := app.Test(req); err != nil {
			t.Fatal(err)
		}
	}

	// Invalid back photo: the front one already stored is discarded.
	post(img.Bytes(), []byte("not an image"), "2010-01-01")
	if len(up.uploaded) != 1 || !strings.HasSuffix(up.uploaded[0], ".jpg image/jpeg") || len(up.deleted) != 1 {
		t.Fatalf("invalid back: uploaded %v deleted %v", up.uploaded, up.deleted)
	}
	// Registration fails after both uploads: both discarded.
	post(img.Bytes(), img.Bytes(), "bad-date")
	if len(up.uploaded) != 3 || len(up.deleted) != 3 {
		t.Fatalf("failed register: uploaded %v deleted %v", up.uploaded, up.deleted)
	}

	p, _ := playerDomain.NewPlayer(uuid.NewString(), "Ana", "Lopez", time.Now(), "F", "NIC", "", "")
	p.IDFrontPath = "id_front/x.jpg"
	if err := repo.Save(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	get := func(url string) (int, string, string) {
		resp, err := app.Test(httptest.NewRequest("GET", url, nil))
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header.Get("Cache-Control")
	}
	front := "/players/" + p.ID + "/id-photo/front"
	up.file = img.Bytes()
	if code, ct, cache := get(front); code != 200 || ct != "image/png" || cache != "private, no-store" {
		t.Errorf("view: %d %q %q", code, ct, cache)
	}
	up.file = []byte("<html><script>alert(1)</script>")
	if code, _, _ := get(front); code != 415 {
		t.Errorf("non-image: %d", code)
	}
	up.downloadErr = errors.New("storage down")
	if code, _, _ := get(front); code != 502 {
		t.Errorf("download error: %d", code)
	}
	for _, u := range []string{"/players/" + p.ID + "/id-photo/back", "/players/" + p.ID + "/id-photo/side", "/players/" + uuid.NewString() + "/id-photo/front"} {
		if code, _, _ := get(u); code != 404 {
			t.Errorf("%s: %d", u, code)
		}
	}
	log.err = errors.New("db down")
	if code, _, _ := get(front); code != 503 {
		t.Errorf("unlogged view: %d", code)
	}
	noStore := web.New()
	noStore.Get("/players/:id/id-photo/:side", handler.NewPlayerHandler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).IDPhoto)
	if resp, err := noStore.Test(httptest.NewRequest("GET", front, nil)); err != nil || resp.StatusCode != 404 {
		t.Errorf("no storage: %v %v", resp, err)
	}

	want := playerDomain.IDAccess{AdminUsername: "boss", PlayerID: p.ID, Action: playerDomain.IDAccessView}
	if len(log.entries) != 4 || log.entries[0] != want {
		t.Errorf("entries = %+v", log.entries)
	}
}
