package acceptance

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
)

// Scenario: the whole-web crawler starts at a seed portal, discovers a second website by
// following a link, describes and classifies both, harvests a netdisk link from a page of
// the second site into the resource library, records the link graph, and honours robots.txt.
func TestWholeWebCrawler(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	var privateHits int
	res := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/robots.txt":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "User-agent: *\nDisallow: /private/\n")
		case "/":
			fmt.Fprint(w, `<html lang="zh-CN"><head><title>小鱼资源分享网</title><meta name="description" content="电影电视剧网盘资源分享"></head>
				<body><a href="/post/1.html">流浪地球3 4K</a> <a href="/private/x">内部</a></body></html>`)
		case "/post/1.html":
			fmt.Fprint(w, `<html><head><title>流浪地球3 4K 国语中字 - 小鱼资源分享网</title></head><body><h1>流浪地球3 4K 国语中字</h1>
				<p>夸克网盘：<a href="https://pan.quark.cn/s/abcdef123456">https://pan.quark.cn/s/abcdef123456</a> 提取码：ab12</p></body></html>`)
		case "/private/x":
			privateHits++
			fmt.Fprint(w, `<html><body>secret <a href="https://pan.quark.cn/s/ffffffffffff">x</a></body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer res.Close()
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<html><head><title>好用网址导航 - 网址大全</title></head><body><a href="%s/">小鱼资源</a></body></html>`, res.URL)
	}))
	defer portal.Close()

	p := ingest.New(pool, ingest.Options{AutoPublish: true, HideAdult: true})
	if err := p.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	c := &crawler.Crawler{Pool: pool, Fetch: fetch.New(pool, 1<<20, "Mozilla/5.0 (compatible; LinkRadar/1.0)", true),
		Ingest: func(ctx context.Context, cands []ingest.Candidate) ([]ingest.ItemResult, error) {
			return p.IngestBatch(ctx, cands), nil
		},
		Classify: &crawler.SiteClassifier{}, AllowLocal: true,
		Cfg: crawler.Config{Seeds: []string{portal.URL + "/"}, NoBuiltinSeeds: true, IdleSeconds: 3, RunMinutes: 1, SitePages: 5, CandidatePages: 20}}
	env := &sources.Env{Source: sources.Source{ID: "webcrawl", MaxConcurrency: 1, PageBudget: 50, RequestIntervalMS: 1000}}
	out, err := c.Discover(ctx, env, "incremental", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(out.Notes)
	if count(t, pool, `SELECT count(*) FROM resources`) != 0 || count(t, pool, `SELECT count(*) FROM sites`) != 1 {
		t.Fatal("portal granted download rights across origins")
	}
	// Grant the second origin explicitly, then verify all original harvesting and robots assertions.
	c.Cfg.Seeds = append(c.Cfg.Seeds, res.URL+"/")
	if _, err := pool.Exec(ctx, `UPDATE crawl_frontier SET fetched_at=now()-interval '2 days' WHERE url=$1`, portal.URL+"/"); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Discover(ctx, env, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(res.URL, "http://")
	var title, cat, status string
	var inbound, resPages int
	if err := pool.QueryRow(ctx, `SELECT s.title, coalesce(c.parent, s.category), s.status, s.inbound, s.resource_pages FROM sites s
		JOIN site_categories c ON c.slug=s.category WHERE s.host=$1`, host).Scan(&title, &cat, &status, &inbound, &resPages); err != nil {
		t.Fatal(err)
	}
	if title != "小鱼资源分享网" || cat != "resource" || status != "ok" || inbound != 1 || resPages != 1 {
		t.Fatalf("resource site: %q %s %s inbound=%d resource_pages=%d", title, cat, status, inbound, resPages)
	}
	pool.QueryRow(ctx, `SELECT category FROM sites WHERE host=$1`, strings.TrimPrefix(portal.URL, "http://")).Scan(&cat)
	if cat != "portal" {
		t.Fatalf("portal classified %s", cat)
	}
	var rtitle, code, src string
	if err := pool.QueryRow(ctx, `SELECT r.title, l.share_code, r.origin_source FROM resources r JOIN resource_links l ON l.resource_id=r.id
		WHERE l.identity='abcdef123456'`).Scan(&rtitle, &code, &src); err != nil {
		t.Fatal(err)
	}
	if rtitle != "流浪地球3 4K 国语中字" || code != "ab12" || src != "web:"+host {
		t.Fatalf("harvested %q %q %q", rtitle, code, src)
	}
	// Links with a known denial must not consume frontier capacity.
	if privateHits != 0 || count(t, pool, `SELECT count(*) FROM crawl_frontier WHERE url LIKE '%/private/x'`) != 0 {
		t.Fatal("disallowed link fetched or admitted")
	}
	// URLs already queued before robots.txt was read must still be checked at fetch time.
	if _, err := pool.Exec(ctx, `INSERT INTO crawl_frontier(url,host,site_id,depth)
		SELECT $1,host,id,1 FROM sites WHERE host=$2`, res.URL+"/private/x", host); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Discover(ctx, env, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	if privateHits != 0 || count(t, pool, `SELECT count(*) FROM crawl_frontier WHERE url LIKE '%/private/x' AND state='skipped' AND error='robots.txt disallows'`) != 1 {
		t.Fatal("queued disallowed link was not skipped")
	}
	if count(t, pool, `SELECT count(*) FROM resource_links WHERE identity='ffffffffffff'`) != 0 {
		t.Fatal("link from a disallowed page harvested")
	}
	// directory pages
	s, err := web.New(pool, testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for _, path := range []string{"/sites", "/sites?q=" + "资源", "/sites?resource=1"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "小鱼资源分享网") {
			t.Fatalf("%s: %d lacks the site", path, rec.Code)
		}
	}
	var sid int64
	pool.QueryRow(ctx, `SELECT id FROM sites WHERE host=$1`, host).Scan(&sid)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", fmt.Sprintf("/sites/%d", sid), nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "流浪地球3") || !strings.Contains(rec.Body.String(), `rel="nofollow noopener noreferrer"`) {
		b := rec.Body.String()
		if i := strings.Index(b, "site-head"); i > 0 {
			b = b[i:]
		}
		t.Fatalf("site page %d: %.3000s", rec.Code, b)
	}
}

// Scenario: adult content is a category that the hide_adult setting shows or hides on the
// public pages at display time; nothing is deleted and switching it back restores it.
func TestAdultContentToggle(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	p := ingest.New(pool, ingest.Options{AutoPublish: true})
	if err := p.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := p.Ingest(ctx, ingest.Candidate{SourceID: "s1", ItemKey: "a1", PageURL: "https://x.example/a1", Title: "成人影片 18禁 合集",
		Links: []ingest.CandidateLink{{URI: "magnet:?xt=urn:btih:2223456789abcdef0123456789abcdef01234567"}}})
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*) FROM resources WHERE category='adult' AND status='published'`); n != 1 {
		t.Fatalf("adult resources %d", n)
	}
	visible := func(want bool) {
		t.Helper()
		s, _ := web.New(pool, testConfig(t))
		h := s.Handler()
		for _, path := range []string{"/api/v1/resources?q=" + "成人影片", "/", fmt.Sprintf("/r/%d", r.ResourceID)} {
			req := httptest.NewRequest("GET", path, nil)
			req.Header.Set("X-LR-Partial", "1")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			// Discovery surfaces always use the stricter recommendation policy.
			expected := want && path != "/"
			if got := strings.Contains(rec.Body.String(), "成人影片 18禁 合集"); got != expected {
				t.Fatalf("%s: visible=%v want %v (status %d)", path, got, expected, rec.Code)
			}
		}
	}
	s, _ := web.New(pool, testConfig(t))
	st := s.Settings.Get(ctx)
	st.HideAdult = true
	if _, err := s.Settings.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	visible(false)
	st.HideAdult = false
	if _, err := s.Settings.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	visible(true)
}

// No ordinary anchor points at either file. The budget is identical on
// both revisions and includes a duplicate and a robots-blocked path.
func TestCatalogFrontier(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/robots.txt":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "User-agent: *\nDisallow: /private/\n")
		case "/":
			fmt.Fprint(w, `<html lang="en"><title>Open dataset repository</title><body><h1>Data</h1><script type="application/ld+json">{"@type":"ItemList","itemListElement":[{"item":{"url":"/dataset/one"}},{"url":"/dataset/two"},{"url":"/dataset/one"},{"url":"/private/one"},{"url":"https://foreign.invalid/detail"}]}</script></body></html>`)
		case "/dataset/one":
			fmt.Fprint(w, `<html><title>GeoArchive Maps</title><body><h1>GeoArchive Maps</h1><a href="https://pan.quark.cn/s/aabbcc112233">GeoArchive Maps</a></body></html>`)
		case "/dataset/two":
			fmt.Fprint(w, `<html><title>GeoArchive Images</title><body><h1>GeoArchive Images</h1><script type="application/ld+json">{"@type":"Dataset","name":"GeoArchive Images","inLanguage":"en","distribution":{"contentUrl":"magnet:?xt=urn:btih:1234567890abcdef1234567890abcdef12345678"}}</script></body></html>`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	// An older build could have queued other hosts. Even a stale job with
	// higher priority than the current custom seed must never be claimed.
	if _, err := pool.Exec(ctx, `INSERT INTO crawl_frontier(url,host,priority)
        VALUES ('https://retired.invalid/','retired.invalid',999)`); err != nil {
		t.Fatal(err)
	}
	p := ingest.New(pool, ingest.Options{AutoPublish: true, HideAdult: true})
	if e := p.ReloadRules(ctx); e != nil {
		t.Fatal(e)
	}
	c := &crawler.Crawler{Pool: pool, Fetch: fetch.New(pool, 1<<20, "LinkRadar/1.0", true), Ingest: func(ctx context.Context, cands []ingest.Candidate) ([]ingest.ItemResult, error) {
		return p.IngestBatch(ctx, cands), nil
	}, Classify: &crawler.SiteClassifier{}, AllowLocal: true, Cfg: crawler.Config{Seeds: []string{site.URL + "/"}, NoBuiltinSeeds: true, NoRender: true, IdleSeconds: 2, RunMinutes: 1, SitePages: 6, CandidatePages: 10}}
	out, err := c.Discover(ctx, &sources.Env{Source: sources.Source{ID: "webcrawl", MaxConcurrency: 1, PageBudget: 6, RequestIntervalMS: 250}}, "incremental", nil)
	if err != nil {
		t.Fatal(err)
	}
	if count(t, pool, `SELECT count(*) FROM crawl_frontier WHERE host='retired.invalid' AND attempts=0 AND state='queued'`) != 1 {
		t.Fatal("legacy job outside the current seed scope was claimed")
	}
	n := count(t, pool, `select count(*) from resources where status='published' and search_tsv @@ 'geoarchive'::tsquery`)
	t.Log("published searchable", n, out.Notes)
	if y := out.Stats.WebYield; y == nil || y.SaveFailed || y.LoadFailed || y.NewSearchable != 2 || count(t, pool, `select coalesce(sum(new_searchable),0) from crawl_site_yield`) != 2 {
		t.Fatalf("unexpected persisted discovery evidence %+v", y)
	}
	if count(t, pool, `SELECT coalesce(sum(hits),0) FROM crawl_language_yield WHERE code='en'`) != 1 {
		t.Fatal("expected one work with language evidence")
	}
	if n != 2 || count(t, pool, `select count(*) from crawl_frontier where host like '%foreign.invalid'`) != 0 {
		t.Fatal("unexpected frontier")
	}
}
