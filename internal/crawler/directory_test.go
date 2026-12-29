package crawler

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestDirectoryMalformedMetadata(t *testing.T) {
	ctx := t.Context()
	c := Crawler{Pool: testdb.New(t), Classify: &SiteClassifier{}}
	if err := c.Classify.Load(ctx, c.Pool); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("https://metadata.example/")
	id, _, err := c.ensureSite(ctx, u, "directory")
	if err != nil {
		t.Fatal(err)
	}
	site, err := c.siteByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	// Attribute values can carry raw NULs even after HTML parsing.
	html := "<title>资料 📚</title><meta name='description' content='资料\x00\t合集'>" +
		"<meta name='keywords' content='图书\xff\xfe公开'><body>正常正文</body>"
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		t.Fatal(err)
	}
	m := readPage(doc)
	if err := c.updateSite(ctx, &site, item{Host: u.Host, SiteID: id, IsHome: true}, m, 200); err != nil {
		t.Fatal(err)
	}
	var title, description, keywords string
	if err := c.Pool.QueryRow(ctx, `SELECT title,description,keywords FROM sites WHERE id=$1`, id).Scan(&title, &description, &keywords); err != nil {
		t.Fatal(err)
	}
	if title != "资料 📚" || description != "资料 合集" || keywords != "图书 公开" {
		t.Fatalf("stored %q / %q / %q", title, description, keywords)
	}
}

func TestDirectoryBudgetExpiryIsNotAVisitDecision(t *testing.T) {
	c := Crawler{Pool: testdb.New(t)}
	e, ok := c.directoryRoot(nil, "https://budget.example/")
	if !ok {
		t.Fatal("invalid fixture")
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	// The batch uses the reason to distinguish a completed check from
	// an in-flight lookup cancelled when the 42-second run budget expired.
	reason, err := c.directoryVisit(ctx, e, time.Second, &runStats{}, 1, 1)
	if !errors.Is(err, context.DeadlineExceeded) || reason != "" {
		t.Fatalf("interrupted site check returned %q, %v", reason, err)
	}
	if _, err := c.Pool.Exec(t.Context(), `INSERT INTO sites(host,url,status) VALUES($1,$2,'blocked')`, e.Host, e.URL); err != nil {
		t.Fatal(err)
	}
	if reason, err := c.directoryVisit(t.Context(), e, time.Second, &runStats{}, 1, 1); err != nil || reason != "blocked" {
		t.Fatalf("blocked site returned %q, %v", reason, err)
	}
}

func TestDirectoryPermissions(t *testing.T) {
	cfg := Config{DirectorySeeds: []string{"https://dir.example/"}, NoBuiltinSeeds: true}
	if cfg.DirectoryEnabled() || len(cfg.AllSeeds()) > 0 {
		t.Fatal("old opt-out must remain effective")
	}
	yes := true
	cfg.Directory = &yes
	if !cfg.DirectoryEnabled() || len(cfg.AllSeeds()) != 0 || len(cfg.CustomSeeds()) != 0 {
		t.Fatal("directory seeds cannot grant resource access")
	}
	c := Crawler{Cfg: cfg, exclude: []string{"blocked.test"}}
	base, _ := url.Parse("https://start.test/")
	for _, bad := range []string{"https://sub.blocked.test/", "https://name:password@bad.test/", "http://127.0.0.1/", "http://[::1]/", "https://bad.test:8080/", "javascript:void(0)", "file://bad.test/x", "/page"} {
		if _, ok := c.directoryRoot(base, bad); ok {
			t.Error(bad)
		}
	}
	e, ok := c.directoryRoot(base, "//www.Sample.test/path?token=private#hash")
	if !ok || e.URL != "https://www.sample.test/" || e.Host != "sample.test" {
		t.Fatal(e)
	}
	ctx := t.Context()
	c.Pool = testdb.New(t)
	if err := c.directoryRoots(ctx, 1000); err != nil {
		t.Fatal(err)
	}
	if err := c.enqueueDirectory(ctx, []directoryEntry{e, e}, "start.test", 2, 10); err != nil {
		t.Fatal(err)
	}
	if err := c.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM directory_frontier WHERE host IN ('sample.test','dir.example'))=2 AND NOT EXISTS(SELECT FROM crawl_frontier) AND NOT EXISTS(SELECT FROM sites) AND NOT EXISTS(SELECT FROM resources)`).Scan(&ok); err != nil || !ok {
		t.Fatal("unverified site visible or resource queued", err)
	}
	if _, err := c.Pool.Exec(ctx, `INSERT INTO sites(host,url,category,status,title) VALUES ('sample.test','https://www.sample.test/','resource','ok','test')`); err != nil {
		t.Fatal(err)
	}
	if n, err := c.autoSeeds(ctx, 5); err != nil || n != 0 {
		t.Fatal("automatic promotion", n, err)
	}
}

func TestSteamStoreOnly(t *testing.T) {
	row := `<a class="search_result_row" data-ds-appid="123" data-ds-itemkey="App_123" data-ds-tagids="[3859,113]" href="https://store.steampowered.com/app/123/Name/?ref=1"><i class="platform_img win"></i><span class="title">标题</span><span class="search_released">2024 年 1 月</span><div data-price-final="0"><span class="discount_final_price free">免费</span></div></a>`
	for _, chinese := range []bool{false, true} {
		u, _ := url.Parse(steamPage(0, chinese))
		b, _ := json.Marshal(map[string]any{"success": 1, "results_html": row + row})
		l, err := readCatalogue(u, b)
		if err != nil || len(l.items) != 1 {
			t.Fatal(err, l)
		}
		item := l.items[0]
		id, err := linkid.Parse(item.ItemKey)
		if err != nil || !linkid.IsLandingPage(id.Provider) || id.Canonical != "https://store.steampowered.com/app/123/" || item.Meta.UpstreamType != "release:pcgame" || !strings.Contains(item.Description, "联机") || (len(item.Meta.Languages) > 0) != chinese {
			t.Fatalf("%+v %v", item, err)
		}
		for _, bad := range []string{strings.ReplaceAll(row, "标题", "测试 Demo"), strings.ReplaceAll(row, "price-final=\"0\"", "price-final=\"100\""), strings.ReplaceAll(row, "store.steampowered.com", "bad.test"), strings.ReplaceAll(row, "App_123", "App_456"), strings.ReplaceAll(row, "discount_final_price free", "discount_final_price")} {
			b, _ = json.Marshal(map[string]any{"success": 1, "results_html": bad})
			l, err = readCatalogue(u, b)
			if err != nil || len(l.items) != 0 {
				t.Fatal(bad, err)
			}
		}
	}
}
