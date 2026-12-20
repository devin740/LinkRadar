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
UPDATE repos SET first_seen_at=now()-interval '25 hours' WHERE id<>4;
UPDATE repos SET first_seen_at=now()-interval '5 minutes' WHERE id=1;
UPDATE repos SET first_seen_at=now()-interval '23 hours' WHERE id=2;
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
		req.AddCookie(&http.Cookie{Name: "lr-lang", Value: "zh-CN"})
		req.AddCookie(&http.Cookie{Name: "lr-per-page", Value: "24"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status || strings.Contains(rec.Body.String(), "ZgotmplZ") {
			t.Fatalf("%s: unexpected response %d or unsafe URL", path, rec.Code)
		}
		return rec.Body.String()
	}
	for path, first := range map[string]string{
		"/code?sort=discovered": "tools", "/code?sort=new": "desk",
		"/code": "tools", "/code?sort=forks": "old", "/code?sort=rising": "desk",
		"/code?sort=growth&lang=Go": "tools", "/code?sort=rising&lang=Rust": "desk",
		"/code?sort=growth": "desk", "/code?platform=Linux": "tools", "/code?topic=macos&lang=Rust": "desk",
		"/code?q=https%3A%2F%2Fgithub.com%2Facme%2Fdesk%2Ftree%2Fmain": "desk",
		"/code?q=docker&cat=development-operations":                    "tools",
	} {
		page := get(path, 200)
		i := strings.Index(page, `class="repo-name"`)
		if i < 0 || !strings.HasPrefix(page[i:], `class="repo-name"><a href="/code/acme/`+first+`"`) || strings.Contains(page, "acme/fork") {
			t.Errorf("wrong first project or fork leaked for %s", path)
		}
	}
	home := get("/", 200)
	if strings.Contains(home, "catalog.css") || strings.Contains(home, `href="/code/rank`) ||
		!strings.Contains(home, `href="/c/video"`) || !strings.Contains(home, `class="home-hero"`) ||
		!strings.Contains(home, `class="quick-search"`) || strings.Count(home, `class="cat-tile-ico"`) != 10 {
		t.Fatal("the resource homepage must keep its category navigation and original layout")
	}
	discovery := get("/code?sort=discovered&lang=Go&page=1", 200)
	if strings.Contains(discovery, "catdir") || strings.Contains(discovery, "/code/rank") || !strings.Contains(discovery, `href="?lang=Go&amp;sort=growth"`) || !strings.Contains(discovery, "catalog.css") ||
		!strings.Contains(discovery, "<strong>2</strong>") || !strings.Contains(discovery, `class="code-activity">共 34 个项目`) {
		t.Fatal("missing inline ranking sorts, code styles or rolling count excluding forks")
	}
	legacy := get("/code/rank?sort=new&lang=Go", 301)
	if !strings.Contains(legacy, "/code?lang=Go&amp;sort=rising") {
		t.Fatal(legacy)
	}
	g := get("/code?sort=growth", 200)
	if strings.Count(g, `class="project"`) != 2 || !strings.Contains(g, "+40") || !strings.Contains(g, "+2<") {
		t.Fatal("growth must use actual snapshots within the date window")
	}
	if strings.Count(get("/code?sort=rising", 200), `class="project"`) != 1 {
		t.Fatal("old or archived project on rising board")
	}
	page := get("/code?page=2", 200)
	if strings.Contains(page, "acme/tools") || strings.Count(page, `class="project"`) != 10 {
		t.Fatal("cookie page size or tie ordering")
	}
	if strings.Count(get("/code?per_page=32", 200), `class="project"`) != 32 {
		t.Fatal("explicit page size should override cookie")
	}
	details := get("/code/ACME/tools", 200)
	if !strings.Contains(details, "https://github.com/acme/tools/releases") || !strings.Contains(details, "/icon/repo/1") || !strings.Contains(details, "#containers") || strings.Contains(details, "javascript:bad") || !strings.Contains(details, "acme/desk") {
		t.Fatal("detail missing icon, signals or related project")
	}
	get("/code/acme/fork", 404)
	get("/icon/repo/4", 404)
	get("/icon/repo/-1", 404)
	get("/icon/other/1", 404)
}

func TestResourceCategoryFilters(t *testing.T) {
	pool := testdb.New(t)
	_, err := pool.Exec(context.Background(), `
INSERT INTO resources(title,category,tags,created_at)
 SELECT 'Title-'||n,'movie','{剧情,2024}',now()-n*interval '1 minute' FROM generate_series(1,4812) n;
INSERT INTO resources(title,category) VALUES ('Manual','dataset'),('Picture','material'),('Series','tv'); INSERT INTO resource_languages SELECT id,ARRAY['zh'] FROM resources;
INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 SELECT id,'baidu','a','https://example.org/a','https://example.org/a','invalid' FROM resources WHERE title='Title-1'
 UNION ALL
 SELECT id,'quark','b','https://example.org/b','https://example.org/b','valid' FROM resources WHERE title='Title-1';`)
	if err != nil {
		t.Fatal(err)
	}
	s, err := web.New(pool, testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	get := func(path string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || strings.Contains(rec.Body.String(), "catdir") {
			t.Fatalf("unexpected category response for %s: %d", path, rec.Code)
		}
		body := rec.Body.String()
		i := strings.Index(body, `class="facets category-facets"`)
		if i < 0 {
			t.Fatal("missing resource filters")
		}
		return body[i:]
	}
	if b := get("/c/movie?per_page=24&page=201&year=2024"); !strings.Contains(b, "Title-4812") ||
		!strings.Contains(b, `href="/c/video?per_page=24&amp;year=2024"`) ||
		!strings.Contains(b, `href="/c/tv?per_page=24&amp;year=2024"`) ||
		!strings.Contains(b, `class="clear-facets" href="/c/video?per_page=24"`) {
		t.Fatal("deep category pages or switching category with filters")
	}
	if !strings.Contains(get("/c/tv?year=1999"), `class="chip active">1999</a>`) ||
		strings.Contains(get("/c/tv"), `class="chip active">1999</a>`) {
		t.Fatal("missing selected year or selected year leaked to another visitor")
	}
	if b := get("/c/dataset"); !strings.Contains(b, `href="/c/files`) || !strings.Contains(b, `href="/c/material`) || strings.Contains(b, "Picture") {
		t.Fatal("missing Files navigation or sibling resources leaked")
	}
	if strings.Contains(get("/c/video?provider=baidu&check=valid"), "Title-1<") ||
		!strings.Contains(get("/c/video?provider=quark&check=valid"), "Title-1<") {
		t.Fatal("link state and provider must match on the same active link")
	}
}

func TestDirectoryCompletesBeyondFiveThousandSites(t *testing.T) {
	pool := testdb.New(t)
	_, err := pool.Exec(context.Background(), `INSERT INTO sites (host,url,status)
	SELECT 'site-'||n||'.example.org','https://site-'||n||'.example.org/','ok'
	FROM generate_series(1,5002) n ORDER BY n`)
	if err != nil {
		t.Fatal(err)
	}
	s, err := web.New(pool, testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for _, path := range []string{"/sites", "/sites?sort=new&per_page=100&page=51"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, "</html>") {
			t.Fatalf("incomplete directory page %s, HTTP %d", path, rec.Code)
		}
		if path != "/sites" && (strings.Count(body, `class="site-card`) != 2 || !strings.Contains(body, "site-1.example.org")) {
			t.Errorf("expected the last two websites on page 51, got %d", strings.Count(body, `class="site-card`))
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/sites", nil).WithContext(ctx))
	if rec.Body.Len() != 0 {
		t.Fatalf("rendered a cancelled directory request, HTTP %d", rec.Code)
	}
}
