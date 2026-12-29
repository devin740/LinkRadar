package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
)

type fixtureWeb struct {
	mu    sync.Mutex
	pages map[string]string
	hits  map[string]int
}

func (w *fixtureWeb) Do(_ context.Context, raw string, opt fetch.Options) (*fetch.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hits[raw]++
	u, err := url.Parse(raw)
	if err != nil || len(opt.AllowedHosts) != 1 || opt.AllowedHosts[0] != u.Hostname() {
		return nil, fmt.Errorf("unscoped request %s", raw)
	}
	if u.Path == "/robots.txt" {
		return &fetch.Response{Status: http.StatusOK, Body: []byte("User-agent: *\nDisallow: /private\n")}, nil
	}
	web, ok := w.pages[raw]
	if !ok {
		return nil, fmt.Errorf("unexpected visit %s", raw)
	}
	return &fetch.Response{Status: http.StatusOK, FinalURL: raw, ContentType: "text/html", Body: []byte(web), Elapsed: time.Second}, nil
}

// A -> B -> /downloads -> C -> /releases. The directory only reads root
// pages. The B-to-C edge must come from the independently leased crawler.
func TestAutomaticChain(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string, want int) {
		t.Helper()
		var n int
		if err := db.QueryRow(ctx, "SELECT count(*) FROM "+query).Scan(&n); err != nil || n != want {
			t.Fatalf("%s got %d want %d: %v", query, n, want, err)
		}
	}
	exec(`INSERT INTO sources (id,kind,name,enabled,config) VALUES
 ('directory','directory','D',true,'{"max_depth":1,"no_builtin_seeds":true}'),
 ('webcrawl','webcrawl','W',true,'{"auto_crawl":true,"auto_continuous":true,"no_builtin_seeds":true}'),
 ('github','github','R',true,'{}')
 ON CONFLICT (id) DO UPDATE SET enabled=true,config=excluded.config`)
	w := &fixtureWeb{hits: map[string]int{}, pages: map[string]string{
		"https://start.example/":          `<title>Public library directory</title><body>Catalogue of public research and teaching materials. <a href="https://tools.example/index?token=never">Open tools</a></body>`,
		"https://tools.example/":          `<title>Open tools</title><body>Free resources for computational sciences. <a href="/about">About us</a><main><a href="/downloads">Download programs</a></main></body>`,
		"https://tools.example/downloads": `<title>Public analysis tools</title><main><a href="/OpenTools-3.1.zip">OpenTools 3.1 archive</a><a href="https://github.com/Org/OpenTools">Sources</a><a href="https://data.example/">Data library</a><a href="https://no.example/" rel="nofollow">Skip</a><a href="https://skip.example/">Excluded</a><a href="/private">Private</a></main>`,
		"https://data.example/":           `<title>Open data repository</title><body>Public census research, sources and files. <a href="/releases">Download releases</a><a href="https://start.example/">Start</a></body>`,
		"https://data.example/releases":   `<title>2026 public census data</title><main><a href="/OpenCensus-2026.zip">Open census data 2026</a><a href="https://start.example/">Back</a><a rel="nofollow" href="/omitted.zip">Omit</a></main>`,
	}}
	pipeline := ingest.New(db, ingest.Options{AutoPublish: true, HideAdult: true})
	if err := pipeline.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	dir := Directory{&Crawler{Pool: db, Classify: &SiteClassifier{}, pageClient: w, Cfg: Config{DirectorySeeds: []string{"https://start.example/"}, SitePages: 1, MaxDepth: 1, AutoCrawl: true, AutoContinuous: true, NoBuiltinSeeds: true, NoProjects: true}}}
	env := &sources.Env{Source: sources.Source{PageBudget: 10, MaxConcurrency: 1}}
	discover := func() {
		t.Helper()
		if _, err := dir.Discover(ctx, env, "incremental", nil); err != nil {
			t.Fatal(err)
		}
	}
	collect := func(automatic bool) {
		t.Helper()
		c := Crawler{Pool: db, Classify: &SiteClassifier{}, pageClient: w, Cfg: Config{AutoCrawl: automatic, AutoContinuous: true, NoBuiltinSeeds: true, ExcludeHosts: []string{"skip.example"}, IdleSeconds: 1},
			Ingest: func(ctx context.Context, candidates []ingest.Candidate) ([]ingest.ItemResult, error) {
				for _, cand := range candidates {
					if !cand.Automatic {
						return nil, fmt.Errorf("automatic origin lost")
					}
				}
				return pipeline.IngestBatch(ctx, candidates), nil
			}}
		r, err := c.Discover(ctx, env, "incremental", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Log(r.Notes)
	}
	discover()
	count("directory_frontier WHERE host='tools.example' AND depth=1 AND fetched_at IS NULL", 1)
	collect(true)
	count("resources", 0)
	discover()
	count("directory_frontier WHERE host='tools.example' AND resource_path='/downloads'", 1)
	collect(false)
	count("crawl_frontier", 0)
	collect(true)
	count("resources WHERE status='pending' AND origin_source='web:tools.example'", 1)
	count("repo_discoveries WHERE full_name='org/opentools'", 1)
	count("directory_frontier WHERE host='data.example' AND origin='tools.example' AND depth=2 AND resource_lead", 1)
	count("directory_frontier WHERE host IN ('no.example','skip.example')", 0)
	discover()
	// A persisted task must stop even when a worker already loaded an enabled config.
	exec(`INSERT INTO crawl_frontier(url,host,site_id,automatic,depth,priority)
 SELECT 'https://data.example/releases',host,id,true,0,89 FROM sites WHERE host='data.example';
 UPDATE sources SET config=config||'{"auto_crawl":false}' WHERE id='webcrawl'`)
	collect(true)
	count("crawl_frontier WHERE automatic AND host='data.example' AND state='queued'", 1)
	exec(`UPDATE sources SET config=config||'{"auto_crawl":true,"auto_publish":true}' WHERE id='webcrawl';
 UPDATE sources SET enabled=false WHERE id='directory'`)
	collect(true)
	count("crawl_frontier WHERE automatic AND host='data.example' AND state='queued'", 1)
	if w.hits["https://data.example/releases"] > 0 {
		t.Fatal("visited a paused automatic page")
	}
	exec(`UPDATE sources SET enabled=true WHERE id='directory'`)
	collect(true)
	count("resources WHERE status='published' AND origin_source='web:data.example'", 1)
	count("sites WHERE auto_seed_at IS NOT NULL", 2)
	count("directory_frontier", 3)
	count("resource_links", 2)
	count("site_links", 3)
	collect(true)
	count("resources", 2)
	for u, n := range w.hits {
		if strings.Contains(u, "private") || strings.Contains(u, ".zip") || strings.Contains(u, "?") || n > 1 {
			t.Errorf("unexpected fetch %s %d", u, n)
		}
	}
}

func TestAutomaticScopeAndPause(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO sources(id,kind,name,enabled,config) VALUES
 ('directory','directory','Directory',true,'{"exclude_hosts":["exclude.example"],"max_depth":2,"min_quality":30}'),
 ('webcrawl','webcrawl','Crawler',true,'{"auto_crawl":true,"auto_sites":1}')
 ON CONFLICT(id) DO UPDATE SET enabled=true,config=excluded.config;
 INSERT INTO sites(host,url,status,discovered_from)
 SELECT h,'https://'||h||'/',CASE WHEN h='hidden.example' THEN 'hidden' ELSE 'ok' END,'parent.example'
 FROM unnest(ARRAY['a.example','downloads.example','hidden.example','sub.exclude.example',
 'private.example','deep.example','manual.example','low.example','block.example']) h;
 INSERT INTO directory_frontier(host,url,origin,priority,depth,quality,checked_at,fetched_at,reason,resource_signal,resource_path)
 SELECT host,url,discovered_from,2,CASE WHEN host='deep.example' THEN 3 ELSE 1 END,
 CASE WHEN host='low.example' THEN 10 ELSE 90 END,now(),now(),
 CASE WHEN host='private.example' THEN 'robots' ELSE '' END,
 CASE host WHEN 'a.example' THEN 0 WHEN 'downloads.example' THEN 1 ELSE 2 END,
 CASE host WHEN 'downloads.example' THEN '//foreign.example/key' ELSE '' END FROM sites`)
	c := Crawler{Pool: db, Cfg: Config{
		Seeds: []string{"https://manual.example/"}, AutoCrawl: true, AutoContinuous: true,
		ExcludeHosts: []string{"block.example"}, NoBuiltinSeeds: true,
	}}
	if err := c.initSeeds(ctx); err != nil || c.auto == nil {
		t.Fatalf("load: %v", err)
	}
	if err := c.prepareAutomatic(ctx, 30); err != nil {
		t.Fatal(err)
	}
	var pages int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM crawl_frontier WHERE automatic`).Scan(&pages); err != nil || pages != 1 {
		t.Fatalf("limit: %d %v", pages, err)
	}
	it, ok, err := c.claim(ctx, 1)
	if err != nil || !ok || it.URL != "https://downloads.example/" || !c.autoAllowed(ctx, it) {
		t.Fatalf("unexpected target %+v %v %v", it, ok, err)
	}
	exec(`UPDATE sources SET config=config||'{"no_cross":true}' WHERE id='directory'`)
	if c.autoAllowed(ctx, it) {
		t.Fatal("cross-site opt-out did not invalidate an outstanding lease")
	}
	c.deferHost(ctx, it, 0)
	c.Cfg.AutoCrawl = false
	if err := c.initSeeds(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := c.claim(ctx, 1); ok || err != nil {
		t.Fatalf("manual run claimed an automatic page: %v", err)
	}
}

func TestAutomaticSamplePage(t *testing.T) {
	const home = "https://library.example/"
	for _, path := range []string{"/", "/login?token=1", "/docs#secret", "//outside.example/", "/../private", "/%2Fsecret", "/manual.pdf", "https://outside.example/"} {
		if got := samplePage(home, path); got != home {
			t.Errorf("unsafe path %q became %q", path, got)
		}
	}
	if got := samplePage(home, "/open/releases"); got != home+"open/releases" {
		t.Fatal(got)
	}
}
