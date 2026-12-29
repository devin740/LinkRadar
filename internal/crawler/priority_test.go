package crawler

import (
	"slices"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestPreferredSchedulingPreservesInventory(t *testing.T) {
	now := time.Now()
	c := Config{PreferredLanguage: "en"}
	if !c.preferred("python.org", "") || c.preferred("python.org", "de") || !c.preferred("anything.test", "en-GB") || c.preferred("anything.com", "") {
		t.Fatal("wrong classification")
	}
	got, want := c.seedsAt(now), (Config{}).seedsAt(now)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatal("dropped languages")
	}
}

func TestIdleQueueDoesNotRankRemovedSeeds(t *testing.T) {
	ctx := t.Context()
	c := &Crawler{Pool: testdb.New(t), Cfg: Config{
		PreferredLanguage: "en", NoBuiltinSeeds: true, Seeds: []string{"https://current.test/"},
	}}
	_, err := c.Pool.Exec(ctx, `INSERT INTO sites(host,url,status,lang,next_crawl_at) VALUES
 ('current.test','https://current.test/','ok','en',now()+interval '1 day'),
 ('removed.test','https://removed.test/','ok','en',now());
 INSERT INTO crawl_frontier(url,host,site_id,state,is_home,fetched_at)
 SELECT url,host,id,'done',true,now() FROM sites WHERE host='current.test';
 INSERT INTO crawl_frontier(url,host,site_id)
 SELECT url||'guide',host,id FROM sites WHERE host='removed.test'`)
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.Discover(ctx, &sources.Env{}, "incremental", nil)
	if err != nil {
		t.Fatal(err)
	}
	if y := r.Stats.WebYield; y == nil || y.LoadFailed || y.LanguageSites != 0 || r.Stats.Requests != 0 {
		t.Fatalf("unexpected scheduling on an empty authorized queue: %+v", y)
	}
}

func TestLanguageAndYieldClaims(t *testing.T) {
	ctx := t.Context()
	c := &Crawler{Pool: testdb.New(t), Cfg: Config{PreferredLanguage: "ja", NoBuiltinSeeds: true, Seeds: []string{"https://example.jp/", "https://python.org/", "https://example2.jp/", "https://unknown.test/"}}}
	m := c.Cfg.SeedLanguageCounts(nil)
	if m["ja"] != 2 || m["en"] != 1 || m["und"] != 1 {
		t.Fatal(m)
	}
	_, err := c.Pool.Exec(ctx, `INSERT INTO sites(host,url,status,lang) VALUES
 ('example.jp','https://example.jp/','ok','de'),('observed.test','https://observed.test/','ok','ja-JP'),
 ('productive.test','https://productive.test/','ok','en'),('blocked.jp','https://blocked.jp/','blocked','ja');
 INSERT INTO crawl_frontier(url,host,site_id,priority) SELECT url||'book',host,id, CASE WHEN host='example.jp' THEN 90 ELSE 10 END FROM sites WHERE status='ok';
 INSERT INTO crawl_site_yield SELECT (now() AT TIME ZONE 'UTC')::date-(CASE WHEN host='productive.test' THEN 1 ELSE 9 END),id,3,3,40,2,0 FROM sites`)
	if err != nil {
		t.Fatal(err)
	}
	c.localized.batches, err = c.languageSites(ctx, 128)
	if err != nil || len(c.localized.batches) != 1 {
		t.Fatal(c.localized, err)
	}
	c.productive.batches, err = c.productiveSites(ctx, 128)
	if err != nil || len(c.productive.batches) != 1 {
		t.Fatal(c.productive, err)
	}
	for i, h := range []string{"observed.test", "productive.test", "example.jp"} {
		it, ok, err := c.claim(ctx, int64(2*i))
		if err != nil || !ok || it.Host != h || it.Localized != (i == 0) || it.Productive != (i == 1) {
			t.Fatal(it, ok, err)
		}
	}
}

func TestLanguageClaimsPreferRecentResourceEvidence(t *testing.T) {
	ctx := t.Context()
	c := &Crawler{Pool: testdb.New(t), Cfg: Config{PreferredLanguage: "en", NoBuiltinSeeds: true}}
	_, err := c.Pool.Exec(ctx, `INSERT INTO sites(host,url,status,lang) VALUES
 ('homepage.test','https://homepage.test/','ok','en'),
 ('multi.test','https://multi.test/','ok','fr'),
 ('stale.test','https://stale.test/','ok','fr');
 INSERT INTO crawl_frontier(url,host,site_id) SELECT url||'book',host,id FROM sites WHERE status='ok';
 WITH a AS (INSERT INTO resources(title,name_key,origin_source,created_at) VALUES
 ('English handbook','a','web:multi.test',now()),('Old handbook','b','web:stale.test',now()-interval '8 days') RETURNING id)
 INSERT INTO resource_languages(resource_id,codes) SELECT id,ARRAY['en'] FROM a`)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.languageSites(ctx, 128)
	if err != nil || len(b) != 2 || b[0].host != "multi.test" || b[1].host != "homepage.test" {
		t.Fatal(b, err)
	}
}

func TestFileActionUsesSpecificDownloadName(t *testing.T) {
	items := directoryCandidates(t, "https://example.org/", `<a href="/dist/project-guide-2.5.zip">Source code</a><a href="/book.epub">local copy</a>`)
	if len(items) != 2 || items[0].Title != "project-guide-2.5.zip" || items[1].Title != "book.epub" {
		t.Fatal(items)
	}
}

func TestLanguageHistorySurvivesUnrelatedRecentTraffic(t *testing.T) {
	ctx := t.Context()
	c := &Crawler{Pool: testdb.New(t), Cfg: Config{PreferredLanguage: "en", NoBuiltinSeeds: true}}
	_, err := c.Pool.Exec(ctx, `INSERT INTO sites(host,url,status,lang) VALUES
 ('unrelated.test','https://unrelated.test/','ok','fr'),
 ('multi.test','https://multi.test/','ok','fr'),
 ('obsolete.test','https://obsolete.test/','ok','fr');
 INSERT INTO crawl_frontier(url,host,site_id) SELECT url||'book',host,id FROM sites WHERE status='ok';
 INSERT INTO crawl_site_yield SELECT (now() AT TIME ZONE 'UTC')::date-(CASE WHEN host='obsolete.test' THEN 8 ELSE 2 END),id,10,9,500,4,0 FROM sites;
 INSERT INTO crawl_language_yield SELECT day,site_id,CASE WHEN host='unrelated.test' THEN 'ja' ELSE 'en' END,4 FROM crawl_site_yield y JOIN sites s ON s.id=y.site_id`)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.languageSites(ctx, 128)
	if err != nil || len(b) != 1 || b[0].host != "multi.test" {
		t.Fatal(b, err)
	}
}

func TestEnglishReservationWithOtherPreference(t *testing.T) {
	ctx := t.Context()
	c := &Crawler{Pool: testdb.New(t), Cfg: Config{PreferredLanguage: "ja", NoBuiltinSeeds: true}}
	_, err := c.Pool.Exec(ctx, `INSERT INTO sites(host,url,status,lang) VALUES
	('global.test','https://global.test/','ok','en-US'), ('local.test','https://local.test/','ok','ja');
	INSERT INTO crawl_frontier(url,host,site_id,priority) SELECT url||'work',host,id,CASE WHEN lang='ja' THEN 95 ELSE 10 END FROM sites WHERE status='ok'`)
	if err != nil {
		t.Fatal(err)
	}
	c.english.batches, err = c.sitesForLanguage(ctx, 128, "en")
	if err != nil {
		t.Fatal(err)
	}
	it, ok, err := c.claim(ctx, 6)
	if err != nil || !ok || it.Host != "global.test" || !it.Localized || !it.EnglishTurn {
		t.Fatal(it, ok, err)
	}
}

func TestColdRankingAndBrowserContention(t *testing.T) {
	ctx := t.Context()
	c := &Crawler{Pool: testdb.New(t), rankingUnavailable: true}
	_, err := c.Pool.Exec(ctx, `INSERT INTO crawl_frontier(url,host,is_home,priority,etag,last_modified) VALUES
	('https://home.test/', 'home.test', true,100,'v1','old'),
	('https://catalog.test/book', 'catalog.test', false,40,'','')`)
	if err != nil {
		t.Fatal(err)
	}
	c.queueSize.Store(2)
	detail, ok, err := c.claim(ctx, 0)
	if err != nil || !ok || detail.Host != "catalog.test" {
		t.Fatal(detail, ok, err)
	}
	home, ok, err := c.claim(ctx, 1)
	if err != nil || !ok || !home.IsHome {
		t.Fatal(home, ok, err)
	}
	if err := c.deferBrowser(ctx, home); err != nil {
		t.Fatal(err)
	}
	var deferred bool
	if err := c.Pool.QueryRow(ctx, `SELECT state='queued' AND attempts=0 AND lease_until IS NULL
		AND next_at>now() AND etag='' AND last_modified='' FROM crawl_frontier WHERE url=$1`, home.URL).Scan(&deferred); err != nil || !deferred || c.queueSize.Load() != 1 || len(c.blocked) != 0 {
		t.Fatal(deferred, err)
	}
}

func TestEnglishRetryAndFreshDetail(t *testing.T) {
	c := &Crawler{Pool: testdb.New(t), Cfg: Config{PreferredLanguage: "ja", NoBuiltinSeeds: true}}
	ctx := t.Context()
	_, err := c.Pool.Exec(ctx, `INSERT INTO sites(host,url,status,lang) VALUES ('fresh.test','https://fresh.test/','ok','en');
 INSERT INTO crawl_frontier(url,host,site_id,priority,fetched_at)
 SELECT url||'known',host,id,100,now() FROM sites WHERE host='fresh.test';
 INSERT INTO crawl_frontier(url,host,site_id,priority)
 SELECT url||'fresh',host,id,10 FROM sites WHERE host='fresh.test';
 INSERT INTO crawl_frontier(url,host,priority) VALUES ('https://fallback.test/','fallback.test',101)`)
	if err != nil {
		t.Fatal(err)
	}
	bs, err := c.sitesForLanguage(ctx, 12, "en")
	if err != nil || len(bs) != 1 {
		t.Fatal(err, bs)
	}
	c.english.batches = append([]siteBatch{{host: "expired.test", urls: []string{"https://expired.test/old"}}}, bs...)
	it, ok, err := c.claim(ctx, 6)
	if err != nil || !ok || it.URL != "https://fresh.test/fresh" || !it.EnglishTurn {
		t.Fatal(it, err)
	}
}

func TestGlobalRotationAndPlaceholder(t *testing.T) {
	ctx := t.Context()
	c := &Crawler{Pool: testdb.New(t), Cfg: Config{PreferredLanguage: "zh"}}
	_, err := c.Pool.Exec(ctx, `INSERT INTO sites(host,url,status,lang) VALUES
 ('eng.test','https://eng.test/','ok','en'), ('fra.test','https://fra.test/','ok','fr-CA'),
 ('local.test','https://local.test/','ok','zh'), ('invalid.test','https://invalid.test/','blocked','de');
 INSERT INTO crawl_frontier(url,host,site_id,priority) SELECT url||'book',host,id,CASE WHEN host='fra.test' THEN 5 ELSE 90 END FROM sites`)
	if err != nil {
		t.Fatal(err)
	}
	c.global.batches, err = c.globalSites(ctx)
	if err != nil || len(c.global.batches) != 1 {
		t.Fatalf("%+v err=%v", c.global, err)
	}
	it, ok, err := c.claim(ctx, 13)
	if err != nil || !ok || it.Host != "fra.test" || !it.GlobalTurn || it.EnglishTurn || it.Localized {
		t.Fatal(it, err)
	}
	for title, want := range map[string]string{"正在确认你是不是机器人！": "blocked", "Making sure you're not a bot!": "blocked", "IIS Windows Server": "unreachable", "Welcome to nginx!": "unreachable", "Guide to bot detection": "", "Windows Server ISO": ""} {
		if got := placeholderKind(title); got != want {
			t.Errorf("%s -> %s", title, got)
		}
	}
}

func TestBatchSiteVotesAndManualLocks(t *testing.T) {
	ctx := t.Context()
	c := &Crawler{Pool: testdb.New(t), Classify: &SiteClassifier{}}
	if err := c.Classify.Load(ctx, c.Pool); err != nil {
		t.Fatal(err)
	}
	_, err := c.Pool.Exec(ctx, `INSERT INTO sites(id,host,url,title,category,status)
 SELECT i,'h'||i||'.example','https://h'||i||'.example/',CASE WHEN i>=5 THEN 'Aster' ELSE 'Museum' END,
 CASE WHEN i<=4 OR i=7 THEN 'culture' ELSE 'uncategorized' END,'ok' FROM generate_series(1,7)i;
 UPDATE sites SET manual_locks=ARRAY['category'] WHERE id=7;
 UPDATE sites SET category_evidence='{"link_graph":"culture"}' WHERE id=4;
 INSERT INTO site_links(from_site,to_site) VALUES (1,5),(5,1),(5,2),(5,4),(1,6),(2,6),(6,3)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.reclassifySites(ctx, []int64{5, 6, 7}); err != nil {
		t.Fatal(err)
	}
	var categories string
	if err := c.Pool.QueryRow(ctx, `SELECT string_agg(category,',' ORDER BY id) FROM sites WHERE id>=5`).Scan(&categories); err != nil || categories != "uncategorized,culture,culture" {
		t.Fatal(categories, err)
	}
}

func TestDirectoryPlaceholders(t *testing.T) {
	ctx := t.Context()
	c := &Crawler{Pool: testdb.New(t), Classify: &SiteClassifier{}}
	if err := c.Classify.Load(ctx, c.Pool); err != nil {
		t.Fatal(err)
	}
	for title, want := range map[string]string{"哪里有刚已注销备案域名买卖": "unreachable", "大量出售备案域名": "unreachable", "已备案企业个人域名购买店铺": "unreachable", "This Domain is For Sale": "unreachable", "域名购买教程": "", "How to buy this domain safely": "", "404 Not Found": "unreachable", "IIS Windows Server 教学课程": ""} {
		if got := placeholderKind(title); got != want {
			t.Errorf("%q => %q", title, got)
		}
	}
	_, err := c.Pool.Exec(ctx, `insert into sites(id,host,url,title,status,manual_locks,resource_links)
 select i,i||'.example','https://example.org','IIS Windows Server','ok',case i when 2 then '{status}' when 3 then '{category}' else '{}' end::text[],case when i=4 then 1 else 0 end from generate_series(1,4) i`)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.reclassifySites(ctx, []int64{1, 2, 3, 4}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := c.Pool.QueryRow(ctx, `select count(*) from sites where (id=1 and status='unreachable') or (id between 2 and 4 and status='ok')`).Scan(&n); err != nil || n != 4 {
		t.Fatal(n, err)
	}
	for title, want := range map[string]string{"ArcGIS Hub": "research", "Bibliothèque numérique": "reading", "電子図書館": "read-ebook", "Cheap flights": "travel", "OpenData": "research"} {
		if got, _, _ := c.Classify.Classify(title, "", "", "a.example", nil); got != want {
			t.Errorf("%s => %s want %s", title, got, want)
		}
	}
}
