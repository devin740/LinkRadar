package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/fetch"
)

const sampleHash = "0123456789abcdef0123456789abcdef01234567"
const sampleMag = "magnet:?xt=urn:btih:" + sampleHash

func TestPublicListings(t *testing.T) {
	const link = `<a href="` + sampleMag + `">Magnet</a>`
	for _, tc := range []struct {
		parse    func(*goquery.Document, string) []ListItem
		row, cat string
	}{
		{calendarlistList, `<table><tr><td></td><td>音樂</td><td class="title"><a href="/topics/view/123">Example</a></td><td>` + link + `</td><td>1 MiB</td></tr></table>`, "音乐"},
		{animeList, `<div class="home_list_entry"><span class="link"><a href="/view/a">Example</a></span>` + link + `<div class="size">1 MiB</div></div>`, "动漫"},
		{tokyoList, `<table class="listing"><tr><td><a href="?cat=3"></a></td><td class="desc-top">` + link + `<a href="/download">Example</a></td><td><a href="details.php?id=1"></a></td></tr><tr><td class="desc-bot">Size: 1 MiB</td></tr></table>`, "漫画"},
		{HashrowsList, `<table class="torrent-list"><tr><td><img class="category-icon" alt="Software - Other"></td><td><a href="/view/123#comments">ignored</a><a href="/view/123">Example</a></td><td>` + link + `</td><td>1 MiB</td></tr></table>`, "软件"},
	} {
		doc, _ := parseDoc([]byte(tc.row))
		items := tc.parse(doc, "https://example.org/")
		if len(items) != 1 || items[0].Title != "Example" || items[0].Category != tc.cat || items[0].Meta.Size != 1<<20 || items[0].Key != "btih:"+sampleHash {
			t.Errorf("%s: %+v", tc.cat, items)
		}
	}
}
func TestHashdetailMetadata(t *testing.T) {
	doc, _ := parseDoc([]byte(`<h1>Example</h1><div class="magnet-box"><input value="` + sampleMag + `"></div>
 <dl class="torrent-info"><dt>大小：</dt><dd>2 GiB</dd><dt>发布日期</dt><dd>2025-06-07 12:13:14</dd><dd><a data-random-domain="javtxt.example"></a></dd></dl>
 <table class="file-list"><tr><td>Example.mkv</td><td>2 GiB</td></tr></table><table class="file-list"><tr><td>Related.mkv</td><td>3 GiB</td></tr></table>`))
	d := HashdetailDetail(doc, "")
	if d.Meta.FilesCount != 1 || d.Meta.Files[0].Path != "Example.mkv" || d.Meta.Size != 2<<30 || d.Meta.UpstreamType != "xxx" || d.PublishedAt == nil || len(d.Links) != 1 {
		t.Fatalf("%+v", d)
	}
}

func fixtureEnv(base string) *Env {
	return &Env{Fetch: fetch.New(nil, 1<<20, "LinkRadar", true), Source: Source{ID: "fixture", RequestIntervalMS: 1, BaseURL: base, PageBudget: 1, ItemBudget: 1}, Known: func(context.Context, string) (KnownItem, bool) { return KnownItem{}, false }}
}
func TestBackfillStaysOnIncompletePage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/listing" {
			fmt.Fprint(w, `<table class="file-list"><tr><td><a href="/!aa">AA</a><a href="/!bb">BB</a><a href="/!aa">Duplicate</a></td></tr></table>`)
		} else {
			fmt.Fprintf(w, `<div class="magnet-box"><input value="%s"></div>`, sampleMag)
		}
	}))
	defer srv.Close()
	env := fixtureEnv(srv.URL)
	p, _ := Profile("hashdetail")
	local := *p
	local.BaseURL = srv.URL
	local.BackfillEntries = []string{srv.URL + "/listing"}
	a := siteAdapter{p: &local, cfg: SiteConfig{RefreshHours: 24}}
	var cursor json.RawMessage
	for i, key := range []string{"/!aa", "/!bb"} {
		res, err := a.Discover(context.Background(), env, "backfill", cursor)
		if err != nil || len(res.Candidates) != 1 || res.Candidates[0].ItemKey != key || res.Partial != (i == 0) {
			t.Fatalf("pass %d: %+v %v", i, res, err)
		}
		var c siteCursor
		if json.Unmarshal(res.Cursor, &c) != nil || c.Page != 2+i {
			t.Fatalf("pass %d: %s", i, res.Cursor)
		}
		cursor = res.Cursor
		env.Known = func(_ context.Context, key string) (KnownItem, bool) {
			return KnownItem{FetchState: "ok", LastFetched: time.Now()}, key == "/!aa"
		}
	}
}

func TestSitemapResumesAcrossShards(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/index":
			fmt.Fprintf(w, `<sitemapindex><sitemap><loc>%s/disk-10</loc></sitemap><sitemap><loc>%s/other</loc></sitemap><sitemap><loc>%s/disk-9</loc></sitemap></sitemapindex>`, base, base, base)
		case "/disk-9", "/disk-10":
			b := base + r.URL.Path
			fmt.Fprintf(w, `<urlset><url><loc>%s/a</loc></url><url><loc>%s/b</loc></url></urlset>`, b, b)
		case "/other":
			t.Error("unrelated child requested")
		default:
			fmt.Fprint(w, `<article><h1>Work</h1><a href="https://pan.quark.cn/s/123abc45">download</a></article>`)
		}
	}))
	defer srv.Close()
	env := fixtureEnv(srv.URL)
	env.Source.Config, _ = json.Marshal(SitemapConfig{SitemapURL: srv.URL + "/index", ChildPrefix: srv.URL + "/disk-", NewestLast: true})
	a, err := NewSitemapAdapter(env.Source)
	if err != nil {
		t.Fatal(err)
	}
	var cursor json.RawMessage
	for _, url := range []string{"/disk-9/a", "/disk-9/b", "/disk-10/a", "/disk-10/b"} {
		res, err := a.Discover(context.Background(), env, "backfill", cursor)
		if err != nil || len(res.Candidates) != 1 || res.Candidates[0].ItemKey != srv.URL+url {
			t.Fatalf("%s: %+v %v", url, res, err)
		}
		cursor = res.Cursor
	}
	res, err := a.Discover(context.Background(), env, "incremental", nil)
	if err != nil || len(res.Candidates) != 1 || !strings.Contains(res.Candidates[0].ItemKey, "disk-10/") {
		t.Fatalf("latest shard: %+v %v", res, err)
	}
}

func TestRSSIdentityAndCursor(t *testing.T) {
	for _, tc := range []struct{ id, xml, cat string }{
		{"academic-rss", `<guid>one</guid><category>Dataset</category><infohash>` + sampleHash + `</infohash><size>1048576</size>`, "数据集"},
		{"episode-rss", `<link>https://episode.example/Home/Episode/` + sampleHash + `</link><enclosure url="https://episode.example/Download/1/` + sampleHash + `.torrent" length="1048576"/>`, ""},
		{"torznab", `<guid>two</guid><torznab:attr name="infohash" value="` + sampleHash + `"/><torznab:attr name="size" value="1048576"/>`, ""},
	} {
		t.Run(tc.id, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, "<rss><channel><item><title>Example</title>%s</item></channel></rss>", strings.ReplaceAll(tc.xml, "https://episode.example", "http://"+r.Host))
			}))
			defer srv.Close()
			env := fixtureEnv(srv.URL)
			env.Source.ID = tc.id
			env.Source.Config, _ = json.Marshal(RSSConfig{FeedURL: srv.URL})
			a, err := NewRSSAdapter(env.Source)
			if err != nil {
				t.Fatal(err)
			}
			res, err := a.Discover(context.Background(), env, "incremental", nil)
			if err != nil || len(res.Candidates) != 1 {
				t.Fatalf("%+v %v", res, err)
			}
			c := res.Candidates[0]
			if c.SourceCategory != tc.cat || len(c.Links) != 1 || !strings.HasPrefix(c.Links[0].URI, sampleMag) || c.Meta.Size != 1<<20 {
				t.Errorf("%+v", c)
			}
			second, err := a.Discover(context.Background(), env, "incremental", res.Cursor)
			if err != nil || len(second.Candidates) > 0 || second.ZeroReason != ZeroNoUpdates {
				t.Errorf("%+v %v", second, err)
			}
		})
	}
}

func TestLatestCatchesUpToPriorListing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := "New"
		if page := r.URL.Query().Get("page"); page == "2" {
			key = "Old"
		} else if page != "" {
			t.Error("followed a page past the overlap")
		}
		fmt.Fprintf(w, `<table class="file-list"><tr><td><a href="/!%s">%s</a></td></tr></table>`, key, key)
	}))
	defer srv.Close()
	env := fixtureEnv(srv.URL)
	env.Source.PageBudget = 3
	env.Known = func(_ context.Context, key string) (KnownItem, bool) {
		return KnownItem{FetchState: "ok", LastFetched: time.Now()}, key == "/!Old"
	}
	p, _ := Profile("hashdetail")
	local := *p
	local.BaseURL = srv.URL
	local.LatestURLs = []string{srv.URL + "/listing"}
	local.ParseList = func(doc *goquery.Document, pageURL string) []ListItem {
		items := HashdetailList(doc, pageURL)
		for i := range items {
			items[i].InlineLinks = hashdetailDetailFromFixture(t).Links
		}
		return items
	}
	a := siteAdapter{p: &local, cfg: SiteConfig{RefreshHours: 24}}
	cursor, _ := json.Marshal(siteCursor{NewestKeys: []string{"/!Old"}})
	res, err := a.Discover(context.Background(), env, "incremental", cursor)
	if err != nil || res.Stats.ListPages != 2 || len(res.Candidates) != 1 || res.Candidates[0].Title != "New" {
		t.Fatalf("%+v %v", res, err)
	}
}
func hashdetailDetailFromFixture(t *testing.T) Detail {
	t.Helper()
	doc, err := parseDoc([]byte(`<div class="magnet-box"><input value="` + sampleMag + `"></div>`))
	if err != nil {
		t.Fatal(err)
	}
	return HashdetailDetail(doc, "")
}

func TestAtomEntryAndEnclosure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<feed><entry><id>stable-id</id><title>Example archive</title>
			<link href="../story/1?a=1&amp;b=2" type="text/html" rel="alternate"/>
			<link href="/files/example.zip" rel="enclosure" length="16384"/>
			<link href="/self.xml" rel="self"/></entry></feed>`)
	}))
	defer srv.Close()
	env := fixtureEnv(srv.URL)
	env.Source.Config, _ = json.Marshal(RSSConfig{FeedURL: srv.URL + "/news/atom.xml"})
	a, err := NewRSSAdapter(env.Source)
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Discover(context.Background(), env, "incremental", nil)
	if err != nil || len(res.Candidates) != 1 {
		t.Fatalf("discover: %+v %v", res, err)
	}
	c := res.Candidates[0]
	if c.ItemKey != "stable-id" || c.PageURL != srv.URL+"/story/1?a=1&b=2" || len(c.Links) != 1 || c.Links[0].URI != srv.URL+"/files/example.zip" || c.Meta.Size != 16384 {
		t.Fatalf("unexpected candidate: %+v", c)
	}
}

func TestAudioFeedLanguageAndDiscovery(t *testing.T) {
	const xml = `<rss><channel><language>en-US</language>
	<item><title>Orbit</title><enclosure type="audio/mpeg" url="https://example.org/1.mp3"/></item>
	<item><title>Pluie</title><language>fr</language><enclosure type="audio/mpeg" url="https://example.org/2.mp3"/></item>
	<item><title>Code</title><enclosure type="application/zip" url="https://example.org/3.zip"/></item>
	</channel></rss>`
	if _, valid, attached := InspectFeed([]byte(xml)); !valid || !attached {
		t.Fatal("missed RSS media")
	}
	if _, _, attached := InspectFeed([]byte(`<rss><channel><item><title>Essay</title><link>https://example.org/page</link></item></channel></rss>`)); attached {
		t.Fatal("article only")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, xml) }))
	defer srv.Close()
	env := fixtureEnv(srv.URL)
	env.Source.Config, _ = json.Marshal(RSSConfig{FeedURL: srv.URL + "/podcast.xml"})
	a, err := NewRSSAdapter(env.Source)
	if err != nil {
		t.Fatal(err)
	}
	r, err := a.Discover(t.Context(), env, "incremental", nil)
	if err != nil || len(r.Candidates) != 3 {
		t.Fatal(err, r)
	}
	for i, lang := range []string{"en", "fr", ""} {
		got := r.Candidates[i].Meta.Languages
		if lang == "" && len(got) > 0 || lang != "" && (len(got) != 1 || got[0].Language != lang) {
			t.Fatal(i, got)
		}
	}
}
