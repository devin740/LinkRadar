package web

import (
	"encoding/json"
	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/shop"
	"github.com/devin740/LinkRadar/internal/testdb"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStoreFilteringAndReleases(t *testing.T) {
	db := testdb.New(t)
	s, err := New(db, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	get := func(path string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Fatalf("%s: %d expected %d", path, w.Code, want)
		}
		return w.Body.String()
	}
	page := get("/apps?q=Visio&os=Linux&cat=office", 200)
	if !strings.Contains(page, "/apps/jgraph/drawio-desktop") || !strings.Contains(page, `data-system="Linux"`) || strings.Contains(page, "/apps/obsproject/obs-studio") {
		t.Fatal("alternative/platform filtering")
	}
	if got := get("/apps/obsproject/obs-studio", 200); !strings.Contains(got, "/releases/download/") || !strings.Contains(got, ".dmg") {
		t.Fatal("release detail missing")
	}
	get("/apps/unknown/unknown", 404)
	a := shop.App{Repo: "test/client", Name: "Test", Cat: "music", License: "MIT", Version: "v1", Packages: []shop.Package{{OS: "Windows", File: "client.exe", Size: 1024, URL: "https://github.com/test/client/releases/download/v1/client.exe"}, {OS: "macOS", File: "bad.dmg", Size: 2048, URL: "https://example.org/bad.dmg"}}}
	b, _ := json.Marshal(a)
	if _, err = db.Exec(t.Context(), `INSERT INTO repos(id,full_name,stars) VALUES(1,'test/client',1000000)`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(t.Context(), `INSERT INTO shop_releases(repo_id,app) VALUES(1,$1)`, b); err != nil {
		t.Fatal(err)
	}
	unknown, err := s.storeCatalog(t.Context())
	if err != nil || len(unknown) != len(shop.Bundled) {
		t.Fatal("stale release metadata cannot establish a license", err)
	}
	if _, err = db.Exec(t.Context(), `UPDATE repos SET license='MIT' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	list, err := s.storeCatalog(t.Context())
	if err != nil || len(list) != len(shop.Bundled)+1 || list[0].Repo != a.Repo || len(list[0].Packages) != 1 {
		t.Fatal("invalid dynamic app", err)
	}
}
