package crawler

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/jackc/pgx/v5"
)

func TestOperatorSeedHarvest(t *testing.T) {
	ctx := t.Context()
	const root = "https://docs.example.org/"
	c := &Crawler{Pool: testdb.New(t), Cfg: Config{Seeds: []string{root}, NoBuiltinSeeds: true}, allowedOrigins: map[string]bool{"https://docs.example.org": true}, allowedDomains: []string{"example.org"}, boiler: map[string]map[string]int{}}
	c.Cfg.Defaults()
	if err := pgx.BeginFunc(ctx, c.Pool, func(tx pgx.Tx) error { return RegisterSeeds(ctx, tx, c.Cfg.Seeds, c.Cfg, Config{}) }); err != nil {
		t.Fatal(err)
	}
	if err := c.prepare(ctx); err != nil {
		t.Fatal(err)
	}
	it, ok, err := c.claim(ctx, 0)
	if !ok || err != nil || it.Priority != 110 || it.SiteID == 0 || c.queueSize.Load() != 0 {
		t.Fatal(it, ok, err, c.queueSize.Load())
	}
	u, _ := url.Parse(root)
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(`<title>Open collection</title><a href="/openarchive-v1.0.zip">Open archive</a>
 <a href="https://pan.quark.cn/s/abcdef123456">Backup</a>
 <a href="magnet:?xt=urn:btih:1111111111111111111111111111111111111111&amp;dn=OpenArchive.iso">Magnet</a>`))
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	c.Ingest = func(_ context.Context, cs []ingest.Candidate) ([]ingest.ItemResult, error) {
		for _, v := range cs {
			if v.PageURL != root {
				t.Errorf("wrong referring page: %q", v.PageURL)
			}
			seen += len(v.Links)
		}
		return nil, nil
	}
	var results []ingest.ItemResult
	n := c.harvestLinks(ctx, it, siteInfo{ID: it.SiteID, ResourcePages: 1}, u, doc, readPage(doc), &runStats{}, nil, &results)
	if n != 3 || seen != 3 {
		t.Fatalf("found %d, ingested %d", n, seen)
	}
	c.finish(ctx, it, "done", 200, n, "")
	if _, err := c.Pool.Exec(ctx, `UPDATE crawl_frontier SET fetched_at=now()-interval '7 hour' WHERE url=$1`, root); err != nil {
		t.Fatal(err)
	}
	if err := c.prepare(ctx); err != nil || c.queueSize.Load() != 1 {
		t.Fatal(err, c.queueSize.Load())
	}
}

func TestSeedIndexPolicy(t *testing.T) {
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<meta name="robots" content="noindex,follow">`))
	if !noIndex(pageIndexPolicy(doc, nil)) {
		t.Fatal("noindex ignored")
	}
	doc, _ = goquery.NewDocumentFromReader(strings.NewReader(`<title>Home</title>`))
	if noIndex(pageIndexPolicy(doc, nil)) || !noIndex(pageIndexPolicy(doc, http.Header{"X-Robots-Tag": {"NONE"}})) {
		t.Fatal("header policy")
	}
	if !dynamicListing([]byte(`<script>fetch('/items').then(x=>items.innerHTML=x)</script>`)) || dynamicListing([]byte(`<script>fetch('/analytics')</script>`)) {
		t.Fatal("dynamic seed detection")
	}
}

func TestEmptyUserQueueWakesDormantWorkers(t *testing.T) {
	c := &Crawler{Pool: testdb.New(t), Cfg: Config{Seeds: []string{"https://docs.example.org/"}, ExcludeHosts: []string{"example.org"}, NoBuiltinSeeds: true, IdleSeconds: 30}, CPUPercent: func(context.Context) int { return 20 }}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result, err := c.Discover(ctx, &sources.Env{Source: sources.Source{ID: "webcrawl", MaxConcurrency: 8, PageBudget: 8}}, "incremental", nil)
	if err != nil || ctx.Err() != nil || result.Stats.Requests != 0 {
		t.Fatalf("empty queue did not finish promptly: %v %v", err, ctx.Err())
	}
}

func TestSubmittedWhileRunning(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	const raw = "https://docs.example.org/new"
	cfg := Config{Seeds: []string{raw}}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return RegisterSeeds(ctx, tx, cfg.Seeds, cfg, Config{}) }); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,config)
 VALUES('webcrawl','webcrawl','test',true,'{"seeds":["https://docs.example.org/new"]}')
 ON CONFLICT(id) DO UPDATE SET enabled=true,config=excluded.config;
 INSERT INTO robots_cache(host,status,body) VALUES('https://docs.example.org',200,E'User-agent: *\nDisallow: /new\n');
 INSERT INTO crawl_frontier(url,host,state,lease_until) VALUES('https://old.example.net/','example.net','running',now()+interval '5 minutes')`)
	if err != nil {
		t.Fatal(err)
	}
	old := Crawler{Pool: pool, Cfg: Config{Seeds: []string{"https://other.example.org/"}}}
	if err := old.initSeeds(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := old.claim(ctx, 0); err != nil || ok {
		t.Fatal("stale origin list claimed the new URL", err)
	}
	web := Crawler{Pool: pool, Cfg: cfg}
	for _, tc := range []struct {
		sql  string
		want bool
	}{
		{"UPDATE sources SET enabled=false WHERE id='webcrawl'", false},
		{"UPDATE sources SET enabled=true,cooldown_until=now()+interval '1 hour' WHERE id='webcrawl'", false},
		{"UPDATE sources SET cooldown_until=null,config='{}' WHERE id='webcrawl'", false},
		{`UPDATE sources SET config='{"seeds":["https://docs.example.org/new"]}' WHERE id='webcrawl'`, true},
		{"SELECT 1", false},
	} {
		if _, err := pool.Exec(ctx, tc.sql); err != nil {
			t.Fatal(err)
		}
		if due, err := SubmissionDue(ctx, pool); err != nil || due != tc.want {
			t.Fatal(tc.sql, due, err)
		}
		if done, err := web.RunSubmitted(ctx, sources.Source{Config: []byte(`{"seeds":["https://docs.example.org/new"]}`)}); err != nil || done != tc.want {
			t.Fatal(tc.sql, done, err)
		}
	}
	var good bool
	if err := pool.QueryRow(ctx, `SELECT state='skipped' AND error='robots.txt disallows' AND attempts=1 AND EXISTS(SELECT FROM crawl_frontier WHERE host='example.net' AND state='running') FROM crawl_frontier WHERE url=$1`, raw).Scan(&good); err != nil || !good {
		t.Fatal(good, err)
	}
}
