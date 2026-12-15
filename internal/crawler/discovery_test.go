package crawler

import (
	"context"
	"errors"
	"net/url"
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
	if f := directLinks(u, doc, linkid.ExtractHTML(doc.Find("body"))); len(f) != 0 {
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
