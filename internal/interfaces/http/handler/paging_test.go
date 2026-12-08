package handler_test

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	playerDomain "table-tennis-backend/internal/domain/player"
	bunRepo "table-tennis-backend/internal/infrastructure/persistence/bun"

	"github.com/google/uuid"
)

// Following the "load more" row from page to page must show every player once.
func TestLongListsLoadInPages(t *testing.T) {
	app, db, _, err := SetupTestApp()
	if err != nil {
		t.Fatal(err)
	}
	repo := bunRepo.NewPlayerRepository(db)
	const players = 120
	for i := range players {
		p := &playerDomain.Player{ID: uuid.NewString(), FirstName: fmt.Sprintf("Zed%03d", i), LastName: "Paged", Gender: "M", Country: "NIC",
			Birthdate: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), SinglesElo: int16(1000 + i%7), DoublesElo: 1000}
		if err := repo.Save(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	login := httptest.NewRequest("POST", "/admin/login", strings.NewReader("username=admin&password=password"))
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginResp, err := app.Test(login, -1)
	if err != nil || len(loginResp.Cookies()) == 0 {
		t.Fatal("login failed", err)
	}

	names := regexp.MustCompile(`Zed\d{3}`)
	more := regexp.MustCompile(`<tr hx-get="([^"]+)" hx-trigger="revealed"`)
	for _, start := range []string{"/rankings/singles", "/admin/players", "/players/search?q=Zed"} {
		seen := map[string]bool{}
		url, pages := start, 0
		for url != "" && pages < 100 {
			req := httptest.NewRequest("GET", url, nil)
			req.AddCookie(loginResp.Cookies()[0])
			if pages > 0 {
				req.Header.Set("HX-Request", "true")
			}
			resp, err := app.Test(req, -1)
			if err != nil || resp.StatusCode != 200 {
				t.Fatal(url, resp.StatusCode, err)
			}
			body, _ := io.ReadAll(resp.Body)
			onPage := map[string]bool{}
			for _, name := range names.FindAllString(string(body), -1) {
				onPage[name] = true
			}
			if len(onPage) > 50 {
				t.Errorf("%s: %d players on one page", url, len(onPage))
			}
			for name := range onPage {
				if seen[name] {
					t.Errorf("%s: %s shown twice", url, name)
				}
				seen[name] = true
			}
			pages++
			url = ""
			if m := more.FindStringSubmatch(string(body)); m != nil {
				url = strings.ReplaceAll(m[1], "&amp;", "&")
			}
		}
		if len(seen) != players || pages < 3 {
			t.Errorf("%s: %d players over %d pages", start, len(seen), pages)
		}
	}
}
