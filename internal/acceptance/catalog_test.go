package acceptance

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
)

func TestProjectCatalogue(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	_, err := pool.Exec(ctx, `
INSERT INTO repos (id,full_name,stars,forks,language,topics,gh_created_at,category,cat_path,homepage,search_tsv)
VALUES
 (1,'acme/tools',100,4,'Go','{linux,containers,docker}',current_date-400,'containers','{development-operations,containers}','javascript:bad',to_tsvector('simple','tools docker containers')),
 (2,'acme/desk',90,8,'Rust','{macos}',current_date-3,'containers','{development-operations,containers}','https://example.com',to_tsvector('simple','desk')),
 (3,'acme/old',80,10,'Go','{windows}',current_date-4,'','{}','',null),
 (4,'acme/fork',300,15,'Go','{windows}',current_date-3,'','{}','',null);
UPDATE repos SET archived=true WHERE id=3;
UPDATE repos SET is_fork=true WHERE id=4;
INSERT INTO repos (id,full_name,stars) SELECT n,'other/repo-'||n,7 FROM generate_series(10,40) n;
INSERT INTO repo_star_history (repo_id,day,stars) VALUES
 (1,current_date-8,20),(1,current_date-6,98),(1,current_date,100),
 (2,current_date-3,50),(2,current_date-2,77),(2,current_date,90),
 (3,current_date,80),(4,current_date-1,20),(4,current_date,300);`)
	if err != nil {
		t.Fatal(err)
	}
	s, err := web.New(pool, testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	get := func(path string, status int) string {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: "lr-per-page", Value: "12"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status || strings.Contains(rec.Body.String(), "ZgotmplZ") {
			t.Fatalf("%s: unexpected response %d or unsafe URL", path, rec.Code)
		}
		return rec.Body.String()
	}
	for path, first := range map[string]string{
		"/code/rank": "tools", "/code/rank?sort=forks": "old", "/code/rank?sort=rising": "desk",
		"/code/rank?sort=growth": "desk", "/code/rank?platform=Linux": "tools", "/code?topic=macos&lang=Rust": "desk",
		"/code?q=https%3A%2F%2Fgithub.com%2Facme%2Fdesk%2Ftree%2Fmain": "desk",
		"/code?q=docker&cat=development-operations":                    "tools",
	} {
		page := get(path, 200)
		i := strings.Index(page, `class="repo-name"`)
		if i < 0 || !strings.HasPrefix(page[i:], `class="repo-name"><a href="/code/acme/`+first+`"`) || strings.Contains(page, "acme/fork") {
			t.Errorf("wrong first project or fork leaked for %s", path)
		}
	}
	g := get("/code/rank?sort=growth", 200)
	if strings.Count(g, `class="place place-`) != 2 || !strings.Contains(g, "+40") || !strings.Contains(g, "+2<") {
		t.Fatal("growth must use actual snapshots within the date window")
	}
	if strings.Count(get("/code/rank?sort=rising", 200), `class="place place-`) != 1 {
		t.Fatal("old or archived project on rising board")
	}
	page := get("/code/rank?page=2", 200)
	if !strings.Contains(page, "place-13") || !strings.Contains(page, "other/repo-19") || strings.Count(page, `class="place place-`) != 12 {
		t.Fatal("cookie page size or tie ordering")
	}
	if strings.Count(get("/code/rank?per_page=30", 200), `class="place place-`) != 30 {
		t.Fatal("explicit page size should override cookie")
	}
	details := get("/code/ACME/tools", 200)
	if !strings.Contains(details, "/icon/repo/1") || !strings.Contains(details, "#containers") || strings.Contains(details, "javascript:bad") || !strings.Contains(details, "acme/desk") {
		t.Fatal("detail missing icon, signals or related project")
	}
	get("/code/acme/fork", 404)
	get("/icon/repo/4", 404)
	get("/icon/repo/-1", 404)
	get("/icon/other/1", 404)
}
