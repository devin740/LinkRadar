package acceptance

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/settings"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
	"github.com/devin740/LinkRadar/internal/worker"
)

// Every public and admin page renders without template errors, with data and logged in.
func TestAllPagesRenderAndSettings(t *testing.T) {
	pool := testdb.New(t)
	cfg := testConfig(t)
	ctx := context.Background()
	p := ingest.New(pool, ingest.Options{AutoPublish: true})
	p.ReloadRules(ctx)
	r, err := p.Ingest(ctx, ingest.Candidate{SourceID: "s1", ItemKey: "1", PageURL: "https://example.com/1", Title: "繁花 电视剧 4K", Description: "简介",
		Meta:  ingest.Meta{Size: 1 << 30, FilesCount: 2},
		Links: []ingest.CandidateLink{{URI: "https://pan.baidu.com/s/1abcdef", Code: "ab12"}, {URI: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=x"}}})
	if err != nil {
		t.Fatal(err)
	}
	addSource(t, pool, "s1", "site", "https://example.com", map[string]any{"profile": "datedlist"})
	addSource(t, pool, "webcrawl", "webcrawl", "", map[string]any{"seeds": []string{}, "no_builtin_seeds": true}) // pinned row on /status
	pool.Exec(ctx, `INSERT INTO crawl_runs (source_id, mode, status, stats, finished_at) VALUES ('s1','incremental','completed','{"candidates":1,"created":1}', now())`)
	pool.Exec(ctx, `INSERT INTO events (kind, message) VALUES ('test','测试事件')`)
	if _, err := web.EnsureAdmin(ctx, pool, "admin", "correct-horse-battery", false); err != nil {
		t.Fatal(err)
	}
	s, err := web.New(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	get := func(path string) string {
		t.Helper()
		resp, err := c.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b strings.Builder
		buf := make([]byte, 32<<10)
		for {
			n, err := resp.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		body := b.String()
		if resp.StatusCode != 200 {
			t.Fatalf("%s: HTTP %d: %.400s", path, resp.StatusCode, body)
		}
		if strings.Contains(resp.Header.Get("Content-Type"), "text/html") && !strings.Contains(body, "</html>") {
			t.Fatalf("%s: incomplete HTML response", path)
		}
		for _, bad := range []string{"ZgotmplZ", "<no value>", "template:"} {
			if strings.Contains(body, bad) {
				t.Fatalf("%s contains %q", path, bad)
			}
		}
		return body
	}
	public := []string{"/", "/search", "/search?q=" + url.QueryEscape("繁花"), "/c/video", "/c/tv", "/c/movie", fmt.Sprintf("/r/%d", r.ResourceID), "/status", "/admin/login",
		"/feed.xml", "/sitemap.xml", "/robots.txt", "/api/status", "/sites", "/sites?q=x", "/sites?cat=video&sort=new", "/sites?resource=1", "/sites?cat=res-netdisk", "/sites?tag=x", "/ai", "/api/activity",
		"/c/files", "/c/course", "/c/video?genre=" + url.QueryEscape("剧情") + "&region=" + url.QueryEscape("大陆") + "&year=2024"}
	for _, path := range public {
		get(path)
	}
	// two-level categories: "电视剧" lands in 影视 > 电视剧; the top-level page includes it
	if !strings.Contains(get("/c/video"), "繁花 电视剧 4K") || !strings.Contains(get("/c/tv"), "繁花 电视剧 4K") || strings.Contains(get("/c/movie"), "繁花 电视剧 4K") {
		t.Fatal("category subtree filtering")
	}
	if !strings.Contains(get("/c/tv"), `class="facets category-facets"`) || !strings.Contains(get("/"), `class="cat-tile-subs"`) {
		t.Fatal("subcategory navigation missing")
	}
	// interface language: browser preference, then an explicit choice (cookie), then back to automatic
	langGet := func(path, accept string) string {
		t.Helper()
		// Match app.js: a cold /status renders live activity first. Only the
		// explicit pending response may be retried, never a missing label.
		deadline := time.Now().Add(30 * time.Second)
		for {
			req, _ := http.NewRequestWithContext(t.Context(), "GET", srv.URL+path, nil)
			req.Header.Set("Accept-Language", accept)
			resp, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("%s: %s, %v", path, resp.Status, err)
			}
			if resp.Request.URL.Path != "/status" || resp.Header.Get("X-LR-Pending") != "1" {
				return string(b)
			}
			if !strings.Contains(string(b), "data-dashboard-pending") || time.Now().After(deadline) {
				t.Fatalf("%s: missing pending marker or statistics did not finish", path)
			}
			time.Sleep(300 * time.Millisecond)
		}
	}
	// Mobile status rows repeat the table headers in the selected language.
	if b := langGet("/status", "en"); !strings.Contains(b, `class="source-health"`) ||
		!strings.Contains(b, `data-label="Last success"`) || !strings.Contains(b, `data-label="Runs (24 h)"`) {
		t.Fatal("status page missing localized mobile source labels")
	}
	if b := langGet("/", "en-US,en;q=0.9"); !strings.Contains(b, `<html lang="en"`) || !strings.Contains(b, ">Home<") {
		t.Fatal("Accept-Language en not applied")
	}
	if b := langGet("/lang?l=ja&next=/status", "en"); !strings.Contains(b, `<html lang="ja"`) || !strings.Contains(b, "稼働状況") {
		t.Fatal("explicit language choice not applied")
	}
	if b := langGet("/c/video", "en"); !strings.Contains(b, `<html lang="ja"`) {
		t.Fatal("language cookie not kept")
	}
	if b := langGet("/lang?l=auto&next=/", "ko"); !strings.Contains(b, `<html lang="ko"`) {
		t.Fatal("follow-system did not clear the choice")
	}
	if b := langGet("/lang?l=de&next=//evil.example", "de"); !strings.Contains(b, `<html lang="de"`) {
		t.Fatal("open redirect not refused")
	}
	langGet("/lang?l=auto&next=/", "zh-CN")
	// AI access: MCP initialize, tools/list, tools/call, and the JSON search API
	mcp := func(body string) string {
		t.Helper()
		resp, err := c.Post(srv.URL+"/mcp", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if b := mcp(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`); !strings.Contains(b, `"tools"`) || !strings.Contains(b, "LinkRadar") {
		t.Fatalf("mcp initialize: %s", b)
	}
	if b := mcp(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`); !strings.Contains(b, "search_resources") || !strings.Contains(b, "get_resource") {
		t.Fatalf("mcp tools/list: %s", b)
	}
	if b := mcp(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_resources","arguments":{"query":"繁花"}}}`); !strings.Contains(b, "繁花") {
		t.Fatalf("mcp search: %s", b)
	}
	if b := mcp(fmt.Sprintf(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_resource","arguments":{"id":%d}}}`, r.ResourceID)); !strings.Contains(b, "pan.baidu.com") || !strings.Contains(b, "ab12") {
		t.Fatalf("mcp get_resource: %s", b)
	}
	if b := get("/api/v1/search?q=" + url.QueryEscape("繁花")); !strings.Contains(b, `"total"`) || !strings.Contains(b, "繁花") {
		t.Fatalf("api search: %s", b)
	}
	home := get("/")
	if !strings.Contains(home, "data-live-status") || !strings.Contains(home, `id="home-overview"`) || !strings.Contains(home, `class="console-mini"`) || !strings.Contains(home, `id="home-charts"`) || !strings.Contains(get("/status"), `class="hchart"`) {
		t.Fatal("homepage monitoring and detailed status charts should both be available")
	}
	// hot searches come from real searches that returned results
	if !strings.Contains(get("/search?q="+url.QueryEscape("繁花")), "繁花") || strings.Contains(get("/"), `value="繁花"`) {
		t.Fatal("passive GET must not add a hot search")
	}
	// RSS and sitemap are well-formed XML containing the resource
	var rss struct {
		Items []struct {
			Title string `xml:"title"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal([]byte(get("/feed.xml")), &rss); err != nil || len(rss.Items) != 1 {
		t.Fatalf("feed: %v %+v", err, rss)
	}
	var st map[string]any
	json.Unmarshal([]byte(get("/api/status")), &st)
	if st["resources"].(float64) != 1 || st["level"] == nil {
		t.Fatalf("status api %v", st)
	}

	// login + admin pages
	form := url.Values{"username": {"admin"}, "password": {"correct-horse-battery"}}
	req, _ := http.NewRequest("POST", srv.URL+"/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", srv.URL)
	if resp, err := c.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("login: %v", err)
	}
	for _, path := range []string{"/admin", "/admin/sources", "/admin/sources/s1", "/admin/jobs", "/admin/events", "/admin/resources",
		fmt.Sprintf("/admin/resources/%d", r.ResourceID), "/admin/categories", "/admin/integrations", "/admin/settings", "/admin/api/overview", "/admin/sites", "/admin/sites?status=pending&resource=1", "/admin/collect", "/admin/backups"} {
		get(path)
	}
	dash := get("/admin")
	if !strings.Contains(dash, "来源健康") || !strings.Contains(dash, `class="spark"`) {
		t.Fatal("dashboard missing sections")
	}
	csrf := between(get("/admin/settings"), `name="csrf" value="`, `"`)

	post := func(path string, v url.Values) {
		v.Set("csrf", csrf)
		req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", srv.URL)
		resp, err := c.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("POST %s: %v %v", path, err, resp)
		}
	}
	// The retired appearance form cannot modify deployment branding.
	before := settings.NewStore(pool, cfg).Get(ctx)
	post("/admin/settings", url.Values{"section": {"site"}, "site_name": {"雷达测试站"}, "tagline": {"x"}, "theme": {"dark"}, "page_size": {"999"}})
	home = get("/")
	if strings.Contains(home, "雷达测试站") {
		t.Fatal("legacy form changed branding")
	}
	post("/admin/settings", url.Values{"section": {"statistics"}})
	saved := settings.NewStore(pool, cfg).Get(ctx)
	if saved.PageSize != before.PageSize || saved.Theme != before.Theme || saved.PublicStatus {
		t.Fatal("unexpected settings after statistics update")
	}
	// public status disabled -> 404
	resp, _ := c.Get(srv.URL + "/api/status")
	if resp.StatusCode != 200 { // still logged in as admin -> allowed
		t.Fatalf("admin should still see status: %d", resp.StatusCode)
	}
	anon, _ := http.Get(srv.URL + "/status")
	if anon.StatusCode != 404 {
		t.Fatalf("status page should be hidden for visitors: %d", anon.StatusCode)
	}

	// pause collection: the scheduler stops dispatching discover jobs
	post("/admin/settings", url.Values{"section": {"collection"}, "collection_paused": {"on"}, "auto_publish": {"on"}})
	rt := worker.New(pool, cfg)
	rt.Pipeline.ReloadRules(ctx)
	pool.Exec(ctx, `UPDATE sources SET next_run_at = now() - interval '1 minute'`)
	worker.ScheduleTickForTest(ctx, rt)
	if n := count(t, pool, `SELECT count(*) FROM jobs WHERE kind='discover'`); n != 0 {
		t.Fatalf("paused collection still dispatched %d jobs", n)
	}
	// a queued (non-manual) discover job is skipped while paused
	jobs.Enqueue(ctx, pool, jobs.Spec{Kind: "discover", Payload: map[string]string{"source_id": "s1"}, DedupeKey: "x"})
	runPending(t, rt, jobs.LaneBackground)
	if n := count(t, pool, `SELECT count(*) FROM crawl_runs`); n != 1 {
		t.Fatalf("paused collection still crawled: %d runs", n)
	}
	pool.Exec(ctx, `UPDATE sources SET enabled=false WHERE id='webcrawl'`) // only s1 is expected to dispatch below
	post("/admin/settings", url.Values{"section": {"collection"}, "auto_publish": {"on"}})
	rt = worker.New(pool, cfg) // settings are cached up to 10 s per process; a fresh process sees them at once
	worker.ScheduleTickForTest(ctx, rt)
	if n := count(t, pool, `SELECT count(*) FROM jobs WHERE kind='discover' AND state='queued'`); n != 1 {
		t.Fatalf("resumed collection did not dispatch: %d", n)
	}

	// add an RSS source from the UI
	post("/admin/sources", url.Values{"kind": {"rss"}, "id": {"my-feed"}, "name": {"我的订阅"}, "url": {"https://example.org/feed.xml"}, "interval_minutes": {"30"}})
	var kind string
	var interval int
	pool.QueryRow(ctx, `SELECT kind, interval_seconds FROM sources WHERE id='my-feed'`).Scan(&kind, &interval)
	if kind != "rss" || interval != 1800 {
		t.Fatalf("source not created: %s %d", kind, interval)
	}

	// 采集设置: crawler parameters and seeds land on the crawler source
	pool.Exec(ctx, `INSERT INTO sources (id, kind, name, enabled, config) VALUES ('directory','directory','网站发现',true,'{}')`)
	post("/admin/collect", url.Values{"section": {"directory"}, "enabled": {"on"}, "cross": {"on"}})
	for _, raw := range []string{"https://docs.example.net/help", "example.org", "EXAMPLE.ORG/", "foo.example"} {
		post("/admin/add-site", url.Values{"url": {raw}})
	}
	post("/admin/collect", url.Values{"section": {"automatic"}, "auto_crawl": {"on"}, "auto_continuous": {"on"}, "auto_sites": {"11"}})
	post("/admin/collect", url.Values{"section": {"crawler"}, "enabled": {"on"}, "concurrency": {"12"}, "pages_per_run": {"800"},
		"host_interval_ms": {"2500"}, "run_interval": {"120"}, "site_pages": {"5"}, "seeds": {"example.org\nhttps://foo.example/"}})
	var conc, budget int
	var seeds, render string
	pool.QueryRow(ctx, `SELECT max_concurrency, page_budget, config->>'seeds', config->>'no_render' FROM sources WHERE id='webcrawl'`).Scan(&conc, &budget, &seeds, &render)
	if conc != 12 || budget != 800 || !strings.Contains(seeds, "https://example.org/") || render != "true" {
		t.Fatalf("crawler settings: %d %d %s render-off=%s", conc, budget, seeds, render)
	}
	dir, err := rt.LoadSource(ctx, "directory")
	if err != nil || strings.Count(seeds, "https://example.org/") != 1 || !strings.Contains(seeds, "docs.example.net/help") || !strings.Contains(string(dir.Config), "docs.example.net/help") || count(t, pool, `SELECT count(*) FROM sources WHERE id='directory' AND enabled AND config->>'no_cross'='false' AND NOT config?'directory_seeds'`) != 1 {
		t.Fatalf("shared seeds: %s, %s, %v", seeds, dir.Config, err)
	}
	if count(t, pool, `SELECT count(*) FROM sources WHERE id='webcrawl' AND config @> '{"auto_crawl":true,"auto_continuous":true,"auto_publish":false,"auto_sites":11}'`) != 1 || !strings.Contains(strings.ReplaceAll(string(dir.Config), " ", ""), `"auto_continuous":true`) {
		t.Fatalf("automatic settings lost in another form or worker: %s", dir.Config)
	}
	post("/admin/collect", url.Values{"section": {"automatic"}, "auto_sites": {"24"}})
	if count(t, pool, `SELECT count(*) FROM sources WHERE id='webcrawl' AND enabled AND config @> '{"auto_crawl":false}' AND config ? 'seeds'`) != 1 {
		t.Fatal("pausing automatic work should preserve manual collection")
	}
	post("/admin/collect", url.Values{"section": {"sites"}})
	var enabled bool
	pool.QueryRow(ctx, `SELECT enabled FROM sources WHERE id='my-feed'`).Scan(&enabled)
	if enabled {
		t.Fatal("site source not disabled from 采集设置")
	}
	for _, tc := range []struct{ lang, directory, crawler string }{
		{"zh-CN", "保存网站发现设置", "保存资源采集设置"},
		{"en", "Save site discovery settings", "Save resource collection settings"},
	} {
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(langGet("/admin/collect", tc.lang)))
		if err != nil || doc.Find("html").AttrOr("lang", "") != tc.lang {
			t.Fatalf("collection settings did not render in %s: %v", tc.lang, err)
		}
		for section, label := range map[string]string{"directory": tc.directory, "crawler": tc.crawler} {
			action := doc.Find("#" + section + ` form[action="/admin/collect"] button[type="submit"]:not([hidden])`)
			if action.Length() != 1 || strings.TrimSpace(action.Text()) != label {
				t.Errorf("%s/%s save action = %q, want %q", tc.lang, section, action.Text(), label)
			}
		}
	}
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	if j := strings.Index(s, b); j >= 0 {
		return s[:j]
	}
	return s
}

func TestOriginCheckWithBrowserHeaders(t *testing.T) {
	pool := testdb.New(t)
	cfg := testConfig(t)
	s, _ := web.New(pool, cfg)
	h := s.Handler()
	try := func(hdr map[string]string) int {
		req := httptest.NewRequest("POST", "/admin/login", strings.NewReader("username=x&password=y"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	// Real browser same-origin form post (Origin may be "null" under strict referrer policies).
	if c := try(map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "null"}); c == 403 {
		t.Fatal("same-origin browser login rejected")
	}
	if c := try(map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "http://example.com"}); c != 403 {
		t.Fatalf("cross-site post accepted: %d", c)
	}
	if c := try(map[string]string{"Origin": "null"}); c != 403 {
		t.Fatalf("bare Origin null accepted: %d", c)
	}
}
