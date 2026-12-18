package crawler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestListingKeysSurviveReorder(t *testing.T) {
	const a = `<li><h3>Example One</h3><a href="https://pan.quark.cn/s/abc12345">下载</a><a href="https://gofile.io/d/hello">下载</a></li>`
	const b = `<li><a href="magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Example+Two">磁力</a></li>`
	keys := map[string]string{}
	for _, html := range []string{a + b, b + a, b} {
		doc, _ := goquery.NewDocumentFromReader(strings.NewReader("<ul>" + html + "</ul>"))
		cands := pageCandidates(item{IsHome: true, URL: "https://example.org/", Host: "example.org"}, siteInfo{}, linkid.ExtractHTML(doc.Find("body")), pageMeta{Title: "Index"})
		if len(cands) != strings.Count(html, "<li>") {
			t.Fatalf("%+v", cands)
		}
		for _, c := range cands {
			if c.Title == "Example One" && len(c.Links) != 2 {
				t.Errorf("mirrors split: %+v", c)
			}
			if key, ok := keys[c.Title]; ok && key != c.ItemKey {
				t.Errorf("%s changed key", c.Title)
			}
			keys[c.Title] = c.ItemKey
		}
	}
	if keys["Example One"] == keys["Example Two"] || len(keys) != 2 {
		t.Errorf("%v", keys)
	}
}

func TestSameTitleDifferentRowsStaySeparate(t *testing.T) {
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<li><h3>Guide</h3><a href="https://gofile.io/d/abcde">下载</a></li>
    <li><h3>Guide</h3><a href="https://gofile.io/d/fghij">下载</a></li>`))
	c := pageCandidates(item{URL: "https://example.org/items", Host: "example.org"}, siteInfo{}, linkid.ExtractHTML(doc.Find("body")), pageMeta{Title: "Books"})
	if len(c) != 2 || c[0].ItemKey == c[1].ItemKey {
		t.Fatal(c)
	}
}

func TestDiscoverFeedsAndPaging(t *testing.T) {
	u, _ := url.Parse("https://example.org/page/5/")
	for _, f := range []string{"/feed/", "/atom.xml"} {
		if feedURL(u, f) != "https://example.org"+f {
			t.Error(f)
		}
	}
	for _, f := range []string{"//another.org/feed", "javascript:alert(1)", "https://a@example.org/foo"} {
		if feedURL(u, f) != "" {
			t.Error(f)
		}
	}
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<a rel="next" href="/page/6/">下一页</a><a href="https://www.mediafire.com/file/abcdef12345/file.zip">下载</a>`))
	next, _ := u.Parse("/page/6/")
	p := scorePage(item{URL: u.String(), Depth: 3}, next, doc.Find("a").First(), func(int) int { return 40 })
	if p.depth != 3 || p.priority <= 40 {
		t.Fatalf("%+v", p)
	}
	if f := pageLinks(u, doc); len(f) != 1 || f[0].Link.Provider != "mediafire" {
		t.Fatalf("duplicate direct: %+v", f)
	}
}
func TestFairClaimAndRecovery(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	c := Crawler{Pool: pool, blocked: map[string]time.Time{"rest.org": time.Now().Add(time.Hour)}}
	c.Cfg.Defaults()
	_, err := pool.Exec(ctx, `INSERT INTO sites(host,url) VALUES('pending.org','https://pending.org/');
 INSERT INTO crawl_frontier(url,host,priority,depth,state) VALUES
 ('https://busy.org/1','busy.org',99,1,'running'),('https://busy.org/2','busy.org',99,1,'queued'),
 ('https://rest.org/','rest.org',100,1,'queued'),('https://top.org/','top.org',95,1,'queued'),
 ('https://low.org/','low.org',5,1,'queued')`)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.recoverHomes(ctx); err != nil {
		t.Fatal(err)
	}
	for i, host := range []string{"pending.org", "low.org", "top.org", ""} {
		it, ok, err := c.claim(ctx, []int64{1, 3, 2, 4}[i])
		if err != nil || ok != (host != "") || it.Host != host {
			t.Fatalf("%s: %+v %v %v", host, it, ok, err)
		}
		if it.Host == "top.org" {
			before := c.queueSize.Load()
			c.fail(ctx, it, 503, "temporarily unavailable", "unreachable", &runStats{})
			if c.queueSize.Load() != before+1 {
				t.Error("retry not included in queue size")
			}
		}
	}
}
func TestFrontierAdmitsBestNewPageAndPublicRepo(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	c := Crawler{Pool: pool}
	c.Cfg.Defaults()
	c.Cfg.SitePages = 1
	u, _ := url.Parse("https://example.org/")
	id, _, err := c.ensureSite(ctx, u, "seed")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `UPDATE sources SET enabled=true WHERE id='github'; INSERT INTO crawl_frontier(url,host,priority,depth) VALUES('https://example.org/known','example.org',90,1)`)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<nav><a href="/about">简介</a></nav>
 <article><a href="/known">下载发布</a><a href="/item">资源合集下载</a></article>
 <a href="https://github.com/Example/Example.git">GitHub</a><a href="https://github.com/example/example/issues/42">Issues</a>
 <a href="https://github.com/topics/go">Topics</a><a rel="nofollow" href="https://github.com/ignored/repo">No</a>
 <a href="https://gofile.io/d/abcdefg">share</a>`))
	if n := c.followLinks(ctx, item{URL: u.String(), Host: "example.org", SiteID: id}, siteInfo{ID: id}, u, doc, &runStats{}); n != 1 {
		t.Fatalf("added: %d", n)
	}
	var repos, sites, pages int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM repo_discoveries WHERE full_name='example/example' AND (SELECT count(*) FROM repo_discoveries)=1),(SELECT count(*) FROM sites WHERE host='gofile.io'),(SELECT count(*) FROM crawl_frontier WHERE url='https://example.org/item')`).Scan(&repos, &sites, &pages)
	if err != nil || repos != 1 || sites != 0 || pages != 1 {
		t.Fatalf("repos %d sites %d pages %d err %v", repos, sites, pages, err)
	}
}

func TestRobotsCachePreservesNetworkFailure(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	if _, err := pool.Exec(ctx, `INSERT INTO robots_cache (host,status,body,fetched_at)
        VALUES ('https://example.org',0,'',now()-interval '45 minutes')`); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("https://example.org/feed")
	_, err := RobotsGate(pool, nil)(ctx, u, time.Second)
	var fe *fetch.Error
	if !errors.As(err, &fe) || sources.ZeroReasonFor(err) != sources.ZeroNetwork || fe.RetryAfter > 15*time.Minute || fe.RetryAfter < 14*time.Minute {
		t.Fatalf("unexpected cached robots failure: %#v", err)
	}
}

func TestDirectoryDiscoversNewDomainsBeforeBudget(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	c := Crawler{Pool: pool}
	c.Cfg.Defaults()
	c.Cfg.NewHostsPerPage = 1
	c.Cfg.MaxDepth = 2
	u, _ := url.Parse("https://index.example.org/catalog?page=4")
	id, _, err := c.ensureSite(ctx, u, "seed")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO sites(host,url) VALUES('known.test','https://known.test/');
		INSERT INTO crawl_frontier(url, host, site_id, depth, priority, is_home)
		SELECT url,host,id,0,100,true FROM sites WHERE host='known.test'`)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<head>
	<link rel="next" href="?page=5"><link rel="next" href="https://outside.test/page/5"></head>
	<nav><a href="https://about.test/">About</a><a href="/entry">About</a></nav>
	<article><a href="https://known.test/download">Downloads</a>
	<a href="https://library.test/">书籍资源</a><a href="https://data.test/">Catalog</a>
	<a href="https://ignored.test/" rel="nofollow">Downloads</a>
	<span role="link" data-href="/entry">资源下载</span></article>`))
	it := item{URL: u.String(), Host: HostKey(u), SiteID: id, Depth: 1}
	for i, want := range []string{"library.test", "data.test"} {
		got := c.followLinks(ctx, it, siteInfo{ID: id}, u, doc, &runStats{})
		if got != []int{2, 0}[i] {
			t.Fatalf("new pages: %d", got)
		}
		var n, banned, pages int
		err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM sites WHERE host=$1),
			(SELECT count(*) FROM sites WHERE host IN ('about.test','outside.test','ignored.test')),
			(SELECT count(*) FROM crawl_frontier WHERE (url='https://index.example.org/catalog?page=5' AND depth=1)
			 OR (url='https://index.example.org/entry' AND priority>20))`, want).Scan(&n, &banned, &pages)
		if err != nil || n != 1 || banned != 0 || pages != 2 {
			t.Fatalf("%s: new=%d banned=%d pages=%d err=%v", want, n, banned, pages, err)
		}
	}
	var pinned, linked, inbound int
	err = pool.QueryRow(ctx, `SELECT
		(SELECT priority FROM crawl_frontier WHERE url='https://known.test/'),
		(SELECT priority FROM crawl_frontier WHERE url='https://library.test/'),
		(SELECT inbound FROM sites WHERE host='library.test')`).Scan(&pinned, &linked, &inbound)
	if err != nil || pinned != 100 || linked != 57 || inbound != 1 {
		t.Fatalf("pinned=%d linked=%d inbound=%d err=%v", pinned, linked, inbound, err)
	}
}

func TestDirectoryPreservesHeadingsAcrossLinkTypes(t *testing.T) {
	u, _ := url.Parse("https://index.example.org/files/")
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<header><a href="a.epub">Installer</a></header>
	<ul><li><h3>历史百科历史百科历史百科</h3><a href="a.epub">Download Now</a>
	<a href="//pan.quark.cn/s/abc789">网盘</a></li>
	<li><h3>第二套</h3> https://gofile.io/d/second </li>
	<li><h3>第三套</h3> 密码 ABCD <button data-copy="网盘 https://pan.quark.cn/s/third789 提取码 X2YZ">复制</button></li>
	<li><a href="./field-guide.epub">Download Now</a></li></ul>`))
	links := pageLinks(u, doc)
	c := pageCandidates(item{URL: u.String(), Host: HostKey(u), IsHome: true}, siteInfo{}, links, pageMeta{Title: "Index"})
	if len(c) != 4 {
		t.Fatalf("candidates: %+v", c)
	}
	want := map[string]int{"历史百科": 2, "第二套": 1, "第三套": 1, "field guide": 1}
	for _, item := range c {
		if want[item.Title] != len(item.Links) {
			t.Errorf("bad grouping: %+v", item)
		}
		delete(want, item.Title)
		if item.Title == "第二套" && item.Links[0].Code != "" || item.Title == "第三套" && item.Links[0].Code != "X2YZ" {
			t.Errorf("cross-row code: %+v", item)
		}
	}
	if len(want) > 0 {
		t.Errorf("missing %v", want)
	}
	if workTitle(pageMeta{Title: "Coast_S02E03_WEB-DL_1080p.mkv"}) != "Coast_S02E03_WEB-DL_1080p.mkv" {
		t.Fatal("lost file metadata")
	}
	if cleanTitle("123123123") != "123123123" || cleanTitle("LovelyLovely") != "LovelyLovely" {
		t.Fatal("short or numeric title truncated")
	}
}

func TestResourceDirectories(t *testing.T) {
	seen := map[string]bool{}
	for _, raw := range concat(resourceDirectories, globalDirectories) {
		n := Normalize(nil, raw)
		u, err := url.Parse(n)
		if n == "" || err != nil || !Crawlable(u) || seen[n] {
			t.Errorf("invalid or duplicate directory %q normalized to %q", raw, n)
		}
		seen[n] = true
	}
	if len((Config{NoBuiltinSeeds: true}).AllSeeds()) != 0 {
		t.Fatal("disabling built-in seeds should exclude directories too")
	}
	t.Logf("default %d, new %d", len(DefaultSeeds), len(globalDirectories))
	var old Config
	if err := json.Unmarshal([]byte(`{"international":false,"seeds":["https://example.net/"]}`), &old); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"https://example.net/", "https://academictorrents.com/collections.php", "https://curlie.org/", "https://www.hao123.com/"} {
		if !slices.Contains(old.AllSeeds(), u) {
			t.Error("missing seed", u)
		}
	}
	old.NoBuiltinSeeds = true
	if !slices.Equal(old.AllSeeds(), old.Seeds) {
		t.Fatal("custom-only config ignored")
	}
	if len((Config{Seeds: originalSeeds}).CustomSeeds()) != 0 {
		t.Fatal("duplicated legacy seeds")
	}
}

func TestAnnouncedFeeds(t *testing.T) {
	base, _ := url.Parse("https://example.org/news/")
	rb := ParseRobots("User-agent: *\nDisallow: /hidden/", "linkradar")
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`
		<link rel="alternate" type="application/rss+xml" href="/comments/feed/">
		<link rel="alternate" type="application/rss+xml" href="/hidden/rss">
		<link rel="alternate" type="application/atom+xml" href="https://elsewhere.org/atom">
		<link rel="alternate" type="application/rss+xml" href="/login-feed" title="Comments feed">
		<link rel="ALTERNATE" type="application/rss+xml; charset=UTF-8" href="/posts.xml">
		<link rel="alternate" type="application/rss+xml" href="/posts.xml#ignored">
		<a href="/profile">RSS</a><a href="/bad/feed" rel="nofollow">RSS</a>
		<a href="atom.xml">Atom</a><a href="/feed/">RSS</a>`))
	got := announcedFeeds(base, doc, rb)
	if strings.Join(got, " ") != "https://example.org/posts.xml https://example.org/news/atom.xml" {
		t.Fatalf("unexpected feeds: %v", got)
	}
}

func TestPostURLs(t *testing.T) {
	body := `<feed>
		<entry><link rel="self" href="/entry.xml"/><link rel="enclosure" href="/large.zip"/>
		<link rel="alternate" type="text/html" href="../post?a=1&amp;b=2"/><link rel="replies" href="/comments"/></entry>
		<entry><link href="/articles/2"/><link rel="self" href="/entry2.xml"/></entry>
		<entry><link href="/articles/2"/></entry>
		<entry><link rel="enclosure" href="/asset.mp3"/></entry></feed>`
	if got := strings.Join(ParseFeed([]byte(body)), " "); got != "../post?a=1&b=2 /articles/2" {
		t.Fatalf("Atom links: %s", got)
	}
	rss := `<rss><channel><item><guid>https://example.org/story</guid></item>
		<item><guid isPermaLink="false">https://example.org/wrong</guid></item>
		<item><guid>not-a-url</guid></item><item><link><![CDATA[/release/3]]></link></item></channel></rss>`
	if got := strings.Join(ParseFeed([]byte(rss)), " "); got != "https://example.org/story /release/3" {
		t.Fatalf("RSS links: %s", got)
	}
}

func TestFeedAndSitemapDiscovery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad.xml":
			fmt.Fprint(w, "<html>Login</html>")
		case "/feed":
			http.Redirect(w, r, "/index/atom.xml", http.StatusFound)
		case "/index/atom.xml":
			fmt.Fprint(w, `<feed><entry><link href="p/1"/></entry><entry><link href="/hidden/post"/></entry>
			<entry><link href="https://another.org/p/7"/></entry></feed>`)
		case "/sitemap.xml":
			fmt.Fprint(w, `<sitemapindex><sitemap><loc>lists/part.xml</loc></sitemap><sitemap><loc>/hidden/private.xml</loc></sitemap></sitemapindex>`)
		case "/lists/part.xml":
			fmt.Fprint(w, `<urlset><url><loc>story</loc></url><url><loc>/hidden/article</loc></url></urlset>`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	home, _ := url.Parse(srv.URL + "/")
	c := Crawler{Fetch: fetch.New(nil, 1<<20, "LinkRadar", true), AllowLocal: true}
	rb := ParseRobots("User-agent: *\nDisallow: /hidden/", "linkradar")
	pages, verified, _ := c.feedPages(context.Background(), home, []string{srv.URL + "/bad.xml", srv.URL + "/feed"}, rb, 0, 5)
	if verified != srv.URL+"/feed" || strings.Join(pages, " ") != srv.URL+"/index/p/1" {
		t.Fatalf("feed: %v %s", pages, verified)
	}
	if got := c.sitemapPages(context.Background(), home, rb, 0, 5); strings.Join(got, " ") != srv.URL+"/lists/story" {
		t.Fatalf("sitemap: %v", got)
	}
}

func TestFullFrontierStillVerifiesSubscriptions(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/news.xml" {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		fmt.Fprint(w, `<rss><channel><item><link>/post</link></item></channel></rss>`)
	}))
	defer srv.Close()
	home, _ := url.Parse(srv.URL + "/")
	c := Crawler{Pool: pool, Fetch: fetch.New(nil, 1<<20, "LinkRadar", true), AllowLocal: true}
	c.Cfg.Defaults()
	c.queueSize.Store(int64(c.Cfg.QueueCap))
	c.queueSitemap(ctx, item{Host: HostKey(home)}, siteInfo{ResourcePages: 1}, home, AllowAll, []string{srv.URL + "/news.xml"}, time.Millisecond, &runStats{})
	var registered, queued bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sources WHERE kind='rss' AND config->>'feed_url'=$1),EXISTS(SELECT 1 FROM crawl_frontier WHERE url=$2)`, srv.URL+"/news.xml", srv.URL+"/post").Scan(&registered, &queued); err != nil || !registered || queued {
		t.Fatalf("registered=%v queued=%v err=%v", registered, queued, err)
	}
}

func TestSiteAllowanceRenewsAndBacklogCounts(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	c := Crawler{Pool: pool}
	c.Cfg.Defaults()
	c.Cfg.SitePages = 3
	home, _ := url.Parse("https://example.org/")
	id, _, err := c.ensureSite(ctx, home, "seed")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE sites SET pages_queued=10000 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO crawl_frontier(url,host,site_id,state,created_at) VALUES
	('https://example.org/known','example.org',$1,'done',now()-interval '30 days'),
	('https://example.org/queued','example.org',$1,'queued',now()-interval '30 days'),
	('https://example.org/fresh','example.org',$1,'done',now())`, id)
	if err != nil {
		t.Fatal(err)
	}
	site, err := c.siteByID(ctx, id)
	if err != nil || site.PagesQueued != 2 {
		t.Fatalf("%+v %v", site, err)
	}
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<a href="/known">下载</a><div role="link" data-url="/late">下载</div><a href="/other">other</a>`))
	if n := c.followLinks(ctx, item{Host: "example.org", SiteID: id, URL: home.String()}, site, home, doc, &runStats{}); n != 1 {
		t.Fatalf("admitted %d", n)
	}
	site, err = c.siteByID(ctx, id)
	if err != nil || site.PagesQueued != 3 {
		t.Fatalf("%+v %v", site, err)
	}
}

func TestReserveAtQueueCapacity(t *testing.T) {
	c := Crawler{Cfg: Config{QueueCap: 100}}
	c.queueSize.Store(98)
	if c.freeSlots(false) != 0 || c.freeSlots(true) != 2 {
		t.Fatal("missing reserved queue space")
	}
	c.queueSize.Store(105)
	if c.freeSlots(true) != 0 {
		t.Fatal("over capacity")
	}
}

func TestArchiveListingFiltersBuildArtifacts(t *testing.T) {
	base, _ := url.Parse("https://example.org/packages/")
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<a href="myapp_1.LOG.gz?mirror=1">构建日志</a>
		<a href="myapp_1.apk">应用下载</a><a href="compiler-tools.7z">7-Zip archive</a>
		<a href="environment.tar.gz">Zip archive</a>`))
	found := pageLinks(base, doc)
	if len(found) != 3 || found[1].Label != "compiler tools" || found[2].Label != "environment" {
		t.Fatalf("unexpected archive listing %+v", found)
	}
}

func TestAlternativeDistributionMarkupAndPlainCatalog(t *testing.T) {
	u, _ := url.Parse("https://example.org/catalog")
	const mag = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Example+Two"
	for _, tc := range []struct{ mime, src string }{
		{"text/plain", "Example One https://pan.quark.cn/s/abc12345\nExample Two " + mag + "\nExample Three https://example.org/files/book.epub\n"},
		{"application/octet-stream", `<!DOCTYPE html><html><body>
			<div role="listitem"><span role="heading">Example One</span><button data-download="https://pan.quark.cn/s/abc12345"></button></div>
			<article><h3>Example Two</h3><button data-magnet-url="` + mag + `"></button></article>
			<div itemscope itemtype="https://schema.org/Dataset"><meta itemprop="name" content="Example Three"><link itemprop="contentUrl" href="/files/book.epub"><meta itemprop="downloadUrl" content="/files/book.epub"></div>
		</body></html>`},
	} {
		body, static := pageBody(tc.mime, []byte(tc.src))
		if body == nil || !static {
			t.Fatal(tc.mime)
		}
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		links := pageLinks(u, doc)
		items := pageCandidates(item{URL: u.String(), Host: HostKey(u), IsHome: true}, siteInfo{}, links, readPage(doc))
		if len(links) != 3 || len(items) != 3 {
			t.Fatalf("%s links=%+v candidates=%+v", tc.mime, links, items)
		}
		names := map[string]bool{}
		for _, it := range items {
			names[it.Title] = true
		}
		if !names["Example One"] || !names["Example Two"] || !names["Example Three"] {
			t.Fatal(tc.mime, names)
		}
	}
	for _, data := range []string{"\x00https://example.org/files/book.epub", "no links"} {
		if b, _ := pageBody("text/plain", []byte(data)); b != nil {
			t.Fatal("unexpected body")
		}
	}
	if b, _ := pageBody("application/pgp-signature", []byte(mag)); b != nil {
		t.Fatal("unexpected signature")
	}
}

func TestRobotsFailureRecoveryAndAdmission(t *testing.T) {
	ctx, pool := t.Context(), testdb.New(t)
	code := 503
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/robots.txt" {
			t.Error(r.URL.Path)
		}
		w.WriteHeader(code)
		fmt.Fprint(w, "User-agent: *\nDisallow: /private/\n")
	}))
	defer srv.Close()
	c := &Crawler{Pool: pool, Fetch: fetch.New(nil, 1<<20, "LinkRadar", true), robots: map[string]*Robots{}, AllowLocal: true}
	c.Cfg.Defaults()
	u, _ := url.Parse(srv.URL + "/")
	st := &runStats{}
	if _, err := c.robotsFor(ctx, u, time.Millisecond, st); fetch.KindOf(err) != fetch.KindServer {
		t.Fatal(err)
	}
	_, err := c.robotsFor(ctx, u, time.Millisecond, st)
	var fe *fetch.Error
	if !errors.As(err, &fe) || fe.RetryAfter < 59*time.Minute || st.requests.Load() != 1 {
		t.Fatal("did not defer transient error", err)
	}
	if _, err = pool.Exec(ctx, "UPDATE robots_cache SET fetched_at=now()-interval '2 hours'"); err != nil {
		t.Fatal(err)
	}
	code = 200
	rb, err := c.robotsFor(ctx, u, time.Millisecond, st)
	if err != nil || rb.Allowed("/private/file") || !rb.Allowed("/public") {
		t.Fatal("bad recovered policy", err)
	}
	id, _, err := c.ensureSite(ctx, u, "seed")
	if err != nil {
		t.Fatal(err)
	}
	n := c.queueTargets(ctx, item{SiteID: id, Host: HostKey(u)}, []pageTarget{{srv.URL + "/private/file", 1, 95}, {srv.URL + "/public", 1, 55}}, 1, st)
	var got string
	if err = pool.QueryRow(ctx, "SELECT url FROM crawl_frontier WHERE site_id=$1", id).Scan(&got); err != nil || n != 1 || got != srv.URL+"/public" {
		t.Fatalf("admitted %d %q: %v", n, got, err)
	}
}
