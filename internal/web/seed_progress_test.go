package web

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/metrics"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestOperatorSeedProgress(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	s, err := New(db, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,config) VALUES
 ('webcrawl','webcrawl','test',true,'{"no_builtin_seeds":true}'),
 ('directory','directory','directory',true,'{}') ON CONFLICT(id) DO UPDATE SET enabled=true,config=excluded.config`)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/admin/add-site", nil)
	urls := []string{"https://docs.example.org/private-path", "https://docs.example.org/next"}
	if n, err := s.saveSeeds(req, urls, true); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	get := func() seedRow {
		t.Helper()
		p := seedPanel{Page: 1, Recent: true}
		if err := s.loadSeedProgress(ctx, &p, false); err != nil || p.Unavailable || len(p.Rows) != 1 {
			t.Fatal(p, err)
		}
		var b bytes.Buffer
		if err := s.pages["zh-CN"]["status"].ExecuteTemplate(&b, "seed-table", p); err != nil || strings.Contains(b.String(), "private-path") {
			t.Fatal(err, b.String())
		}
		return p.Rows[0]
	}
	a := get()
	if a.Queued != 2 || a.Stage != "排队中" || a.Directory != "已登记" || len(a.Entries) != 2 {
		t.Fatalf("%+v", a)
	}
	_, err = db.Exec(ctx, `UPDATE crawl_frontier SET state='running',lease_until=now()+interval '5 minutes';
 UPDATE sites SET status='ok' WHERE host='example.org';
 INSERT INTO site_activity(host,engine) VALUES('example.net','directory');
 INSERT INTO site_activity(host,engine,started_at) VALUES('expired.net','webcrawl',now()-interval '30 minutes');`)
	if err != nil {
		t.Fatal(err)
	}
	if get().Stage != "采集中" {
		t.Fatal("not running")
	}
	activity, err := s.activityDB(ctx)
	if err != nil {
		t.Fatal(err)
	}
	live := map[string]bool{}
	for _, it := range activity.Running {
		if it.Kind == "site" {
			live[it.Text] = true
		}
	}
	if len(live) != 2 || !live["docs.example.org"] || !live["example.net"] {
		t.Fatalf("unexpected public activity: %v", live)
	}
	_, err = db.Exec(ctx, `UPDATE crawl_frontier SET state='done',lease_until=null,http_status=200,fetched_at=now(), found_links=3;
 WITH r AS (INSERT INTO resources(title,name_key,status) VALUES('Fixture','fixture','published') RETURNING id),
 links AS (INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 SELECT r.id,p,p,'https://cdn.example.net/file','fixture',v FROM r CROSS JOIN (VALUES('direct','valid'),('quark','unchecked'),('magnet','unsupported')) AS t(p,v) RETURNING id)
 INSERT INTO link_occurrences(link_id,source_id,page_url,raw_uri)
 SELECT l.id,'web:example.org',f.url,'test' FROM links l CROSS JOIN crawl_frontier f`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ filter, host string }{{"with", "docs.example.org"}, {"without", "empty.example.org"}} {
		p := seedPanel{Page: 99, Origin: "custom", Availability: tc.filter}
		seedHosts(&p, crawler.Config{Seeds: append(urls, "https://empty.example.org/")})
		if err := s.filterSeeds(ctx, &p); err != nil {
			t.Fatal(err)
		}
		p.paginate()
		if p.Total != 1 || p.With != 1 || p.Without != 1 || p.User != 1 || p.Rows[0].Host != tc.host || p.Page != 1 {
			t.Fatalf("filter %q: %+v", tc.filter, p)
		}
	}
	for _, query := range []string{"resources=with&origin=custom", "seed_q=docs.example.org"} {
		r := httptest.NewRequest("GET", "/admin/sources?"+query, nil)
		p := s.seedProgress(r, false)
		if p.Unavailable || p.Total != 1 || p.Rows[0].Resources != 1 || !p.Rows[0].Published {
			t.Fatalf("lost published count on %s: %+v", query, p)
		}
		var b bytes.Buffer
		if err := s.pages["zh-CN"]["status"].ExecuteTemplate(&b, "seed-inventory", p); err != nil || !strings.Contains(b.String(), `class="seed-total seed-positive">1</strong>`) {
			t.Fatalf("missing inventory count: %v %s", err, b.String())
		}
	}
	for _, origin := range []string{"catalogue", "homepage", "builtin"} {
		req := httptest.NewRequest("GET", "/admin/sources?origin="+origin+"&resources=without", nil)
		p := s.seedProgress(req, false)
		if p.Unavailable || p.Total == 0 || p.Catalogue == 0 || p.Homepage == 0 || p.Builtin != p.Catalogue+p.Homepage || p.Total != p.Without || p.Origin != origin {
			t.Fatalf("unexpected %s counts %d %d %d", origin, p.Total, p.Catalogue, p.Homepage)
		}
		for _, row := range p.Rows {
			if row.Custom || row.Published || origin == "catalogue" && row.Scope != "资源目录" || origin == "homepage" && row.Scope != "仅检查首页" {
				t.Fatalf("%s included %s %s", origin, row.Host, row.Scope)
			}
		}
		var b bytes.Buffer
		if err := s.pages["zh-CN"]["status"].ExecuteTemplate(&b, "seed-inventory", p); err != nil || !strings.Contains(b.String(), "origin="+origin+"#seed-sites\" aria-current=\"page") {
			t.Fatalf("inactive %s: %v", origin, err)
		}
	}
	// Simulate opening the page after the original zero-count snapshot expired.
	s.cache.mu.Lock()
	s.cache.m["seed-counts:"+seedRevision([]string{"docs.example.org"})].at = time.Now().Add(-time.Minute)
	s.cache.mu.Unlock()
	a = get()
	if a.Stage != "已收录" || a.Directory != "已收录" || a.Resources != 1 || a.Valid != 1 || a.Pending != 1 || a.Unverified != 1 || a.Direct != 1 || a.Cloud != 1 || a.Magnet != 1 || a.Found != 6 {
		t.Fatalf("%+v", a)
	}
	if n, e := s.saveSeeds(req, urls, true); n != 0 || e != nil || get().Queued != 0 {
		t.Fatal("duplicate restarted a completed job", n, e)
	}
	if _, err := db.Exec(ctx, `UPDATE crawl_frontier SET state='failed',http_status=404,found_links=0,fetched_at=now() WHERE url=$1`, urls[1]); err != nil {
		t.Fatal(err)
	}
	if row := get(); row.Stage != "部分页面失败" || row.Resources != 1 || row.Failed != 1 || row.HTTP != 404 {
		t.Fatalf("unexpected mixed state: %+v", row)
	}
	if _, err := db.Exec(ctx, `UPDATE crawl_frontier SET state='failed',http_status=404,found_links=0,fetched_at=now()`); err != nil {
		t.Fatal(err)
	}
	if row := get(); row.Stage != "访问失败" {
		t.Fatal(row.Stage)
	}

}

func TestSeedInventoryPagination(t *testing.T) {
	cfg := crawler.Config{Seeds: []string{"https://first.example/a", "https://second.example/", "https://first.example/b"}}
	p := seedPanel{Page: 1}
	seedInventory(&p, cfg)
	if p.Total < 25 || len(p.Rows) != 24 || p.Next != 2 || p.Rows[0].Host != "first.example" || len(p.Rows[0].Entries) != 2 {
		t.Fatal(p.Total, p.Next)
	}
	p = seedPanel{Page: 10000, Query: "first.example"}
	seedInventory(&p, cfg)
	if p.Total != 1 || p.Page != 1 || p.Rows[0].Host != "first.example" {
		t.Fatal(p)
	}
}

func TestResourceHours(t *testing.T) {
	all := []metrics.HourPoint{{Created: 1691, Repositories: 1691}, {Created: 12, Repositories: 8, Updated: 3}}
	filtered := resourceHours(all)
	if all[0].Created != 1691 || filtered[0].Created != 0 || filtered[1].Created != 4 || filtered[1].Repositories != 0 || filtered[1].Updated != 3 {
		t.Fatal(all, filtered)
	}
}

func TestFilteredCountsReusePublisherSnapshot(t *testing.T) {
	hosts := firstPublisherHosts()[:2]
	counts := map[string]seedCounts{hosts[0]: {Resources: 8}, hosts[1]: {Resources: 9}}
	s := &Server{}
	s.cache.m = map[string]*swrEntry{"seed-counts:publishers": {v: counts, at: time.Now(), ready: make(chan struct{})}}
	close(s.cache.m["seed-counts:publishers"].ready)
	rows := map[string]*seedRow{hosts[0]: {Published: true}, hosts[1]: {}}
	p := seedPanel{Availability: "with", Origin: "builtin", Page: 1}
	s.inventoryCounts(t.Context(), &p, rows, hosts)
	if len(s.cache.m) != 1 || rows[hosts[0]].Resources != 8 || rows[hosts[1]].Resources != 0 || p.Refreshing {
		t.Fatalf("stale or duplicate aggregation: %+v %+v", rows[hosts[0]], rows[hosts[1]])
	}
}

func TestDirectoryReasonsReport(t *testing.T) {
	pool := testdb.New(t)
	s, err := New(pool, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(t.Context(), `INSERT INTO directory_frontier(host,url,origin,priority,checked_at,reason)
 VALUES('docs.example.org','https://docs.example.org/','seed',50,now(),'robots'),('old.example.org','https://old.example.org/','seed',50,now()-interval '26 hours','quality')`)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/admin/collect/reasons", nil)
	req.Header.Set("Accept-Language", "zh-CN")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code == 200 {
		t.Fatal("report must require admin")
	}
	w = httptest.NewRecorder()
	s.adminDirectoryReasons(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "站点访问限制") || strings.Contains(w.Body.String(), "质量不足") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestSourceProgressUsesLiveScheduling(t *testing.T) {
	row := SourceRow{NextRun: time.Now().Add(-time.Hour)}
	health := metrics.SourceHealth{Enabled: true, Level: metrics.Good, LevelText: "正常"}
	if p := row.Progress(false, health); p.Text != "已停用" || p.Next != nil {
		t.Fatal(p)
	}
	row.Enabled = true
	if p := row.Progress(false, health); p.Text != "等待首次运行" || p.Next != nil {
		t.Fatal(p)
	}
	next := time.Now().Add(time.Hour)
	row.CooldownUntil = &next
	if p := row.Progress(false, health); p.Text != "冷却中" || p.Next == nil || !p.Next.Equal(next) {
		t.Fatal(p)
	}
	if p := row.Progress(true, health); p.Text != "采集已暂停" || p.Next != nil {
		t.Fatal(p)
	}
	past := time.Now().Add(-time.Minute)
	row.CooldownUntil, row.LastRun = &past, &past
	row.NextRun = next
	row.Status = "error"
	if p := row.Progress(false, health); p.Text != "异常" || p.Next == nil || !p.Next.Equal(next) {
		t.Fatal(p)
	}
}
