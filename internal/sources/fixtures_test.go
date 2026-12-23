package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/devin740/LinkRadar/internal/fetch"
)

func fixture(t *testing.T, name string) []byte {
	b, err := os.ReadFile("../../testdata/fixtures/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func gbDoc(t *testing.T, name string) *goquery.Document {
	b, err := simplifiedchinese.GB18030.NewDecoder().Bytes(fixture(t, name))
	if err != nil {
		t.Fatal(err)
	}
	d, _ := goquery.NewDocumentFromReader(bytes.NewReader(b))
	return d
}

func utfDoc(t *testing.T, name string) *goquery.Document {
	d, _ := goquery.NewDocumentFromReader(bytes.NewReader(fixture(t, name)))
	return d
}

func TestDatedlistFixtures(t *testing.T) {
	p, _ := Profile("datedlist")
	items := p.ParseList(gbDoc(t, "datedlist_home.html"), "https://www.datedlist.example/")
	if len(items) < 20 {
		t.Fatalf("list items: %d", len(items))
	}
	if items[0].PublishedAt == nil || items[0].Key == "" || items[0].Title == "" {
		t.Errorf("%+v", items[0])
	}
	d := p.ParseDetail(gbDoc(t, "datedlist_detail.html"), "https://www.datedlist.example/bd/20261111/60931.htm")
	if d.Title != "不列颠之战" {
		t.Errorf("title %q", d.Title)
	}
	providers := map[string]int{}
	codes := 0
	for _, l := range d.Links {
		providers[l.Link.Provider]++
		if l.Code != "" {
			codes++
		}
	}
	if providers["baidu"] == 0 || providers["quark"] == 0 || providers["magnet"] == 0 || codes == 0 {
		t.Errorf("links %v codes %d", providers, codes)
	}
}

func TestCategorylistFixtures(t *testing.T) {
	p, _ := Profile("categorylist")
	items := p.ParseList(utfDoc(t, "categorylist_list.html"), "https://www.categorylist.example/dianshiju/guoju/")
	tv := 0
	for _, it := range items {
		if it.Category == "电视剧" {
			tv++
		}
	}
	if len(items) < 10 || tv < 10 {
		t.Fatalf("list: %d tv=%d", len(items), tv)
	}
	d := p.ParseDetail(utfDoc(t, "categorylist_detail.html"), "https://www.categorylist.example/dianshiju/guoju/30166.html")
	if d.Title == "" || len(d.Links) < 3 {
		t.Fatalf("detail %q links %d", d.Title, len(d.Links))
	}
	hasXunleiCode := false
	for _, l := range d.Links {
		if l.Link.Provider == "xunlei" && l.Code == "49cp" {
			hasXunleiCode = true
		}
	}
	if !hasXunleiCode {
		t.Errorf("xunlei code missing: %+v", d.Links)
	}
}

func TestInlineepisodesInlineList(t *testing.T) {
	p, _ := Profile("inlineepisodes")
	items := p.ParseList(utfDoc(t, "inlineepisodes_new.html"), "https://inlineepisodes.example/new/")
	if len(items) < 100 {
		t.Fatalf("items %d", len(items))
	}
	it := items[0]
	if it.Key == "" || it.Title == "" || len(it.InlineLinks) == 0 || it.PublishedAt == nil {
		t.Errorf("%+v", it)
	}
}

func Test488ArticleAndSitemap(t *testing.T) {
	doc := utfDoc(t, "article_page.html")
	d := ParseGenericDetail(doc, "h1.tit", "#article-body, #article-down", []string{" - 文章目录"})
	if d.Title != "windows网卡切换小工具" || len(d.Links) == 0 {
		t.Fatalf("%q %+v", d.Title, d.Links)
	}
	sm, err := parseSitemap(fixture(t, "article_sitemap_articles.xml"))
	if err != nil || len(sm.URLs) < 100 || parseLastMod(sm.URLs[0].LastMod).IsZero() {
		t.Fatalf("sitemap: %v %d", err, len(sm.URLs))
	}
	idx, _ := parseSitemap(fixture(t, "article_sitemap_index.xml"))
	if len(idx.Sitemaps) != 6 {
		t.Errorf("index children %d", len(idx.Sitemaps))
	}
}

func TestHashrowsRSS(t *testing.T) {
	items, err := parseFeed(fixture(t, "hashrows_rss.xml"))
	if err != nil || len(items) < 20 {
		t.Fatalf("%v %d", err, len(items))
	}
	if items[0]["infoHash"] == "" || items[0]["title"] == "" || parseHumanSize(items[0]["size"]) == 0 {
		t.Errorf("%v", items[0])
	}
}

// The generic site engine against a local server: discovery, known-item skipping,
// zero-yield diagnosis and pagination for backfill.
func TestSiteEngineAgainstLocalServer(t *testing.T) {
	page1 := `<html><body><a href="/d/1.html">资源一 电视剧</a><a href="/d/2.html">资源二</a></body></html>`
	mux := http.NewServeMux()
	var challenge bool
	mux.HandleFunc("/list/", func(w http.ResponseWriter, r *http.Request) {
		if challenge {
			w.WriteHeader(403)
			w.Write([]byte("<title>Just a moment...</title>"))
			return
		}
		if r.URL.Query().Get("p") == "3" {
			w.Write([]byte("<html><body>empty</body></html>"))
			return
		}
		w.Write([]byte(page1))
	})
	mux.HandleFunc("/d/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "2.html") {
			w.Write([]byte(`<div id="c">没有链接</div>`))
			return
		}
		w.Write([]byte(`<div id="c"><a href="https://pan.quark.cn/s/abcdef123456">夸克</a> 链接：https://pan.baidu.com/s/1xyz 提取码：ab12</div>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	reD := srv.URL + "/d/"
	registerProfile(&SiteProfile{
		ID: "local", BaseURL: srv.URL, Caps: []string{CapLatest}, LatestURLs: []string{srv.URL + "/list/"},
		BackfillEntries: []string{srv.URL + "/list/"},
		PageURL:         func(e string, n int) string { return e + "?p=" + string(rune('0'+n)) },
		ParseList: func(doc *goquery.Document, u string) []ListItem {
			var out []ListItem
			doc.Find("a").Each(func(_ int, a *goquery.Selection) {
				h := absURL(u, a.AttrOr("href", ""))
				if strings.HasPrefix(h, reD) {
					out = append(out, ListItem{Key: h, URL: h, Title: a.Text()})
				}
			})
			return out
		},
		ParseDetail: func(doc *goquery.Document, u string) Detail {
			return ParseGenericDetail(doc, "", "#c", nil)
		},
	})
	src := Source{ID: "local", BaseURL: srv.URL, Config: json.RawMessage(`{"profile":"local","hosts":["127.0.0.1"]}`), PageBudget: 3, ItemBudget: 10, RequestIntervalMS: 1, TimeoutSeconds: 5}
	a, err := NewSiteAdapter(src)
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]KnownItem{}
	env := &Env{Fetch: fetch.New(nil, 1<<20, "test", true), Source: src,
		Known: func(_ context.Context, k string) (KnownItem, bool) { v, ok := known[k]; return v, ok }}
	res, err := a.Discover(context.Background(), env, "incremental", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 1 || len(res.Candidates[0].Links) != 2 || res.Candidates[0].Links[1].Code != "ab12" {
		t.Fatalf("%+v", res.Candidates)
	}
	for _, it := range res.Items {
		known[it.ItemKey] = KnownItem{LastFetched: time.Now(), FetchState: it.State}
	}
	res, _ = a.Discover(context.Background(), env, "incremental", res.Cursor)
	if len(res.Candidates) != 0 || res.ZeroReason != ZeroNoUpdates {
		t.Fatalf("second run: %+v", res)
	}
	challenge = true
	res, err = a.Discover(context.Background(), env, "incremental", res.Cursor)
	if err == nil || res.ZeroReason != ZeroRestricted {
		t.Fatalf("challenge: %v %+v", err, res.ZeroReason)
	}
	challenge = false
	// backfill: page 2 has items (all known), page 3 empty -> done
	res, err = a.Discover(context.Background(), env, "backfill", nil)
	if err != nil || !res.Done {
		t.Fatalf("backfill: %v %+v", err, res)
	}
}

func init() {
	for id, host := range map[string]string{"datedlist": "www.datedlist.example", "categorylist": "www.categorylist.example", "inlineepisodes": "inlineepisodes.example", "hashdetail": "hashdetail.example", "sizelist": "sizelist.example", "releaselist": "releaselist.example", "calendarlist": "calendarlist.example"} {
		p, ok := siteTemplate(id, "https://"+host)
		if !ok {
			panic(id)
		}
		registerProfile(p)
	}
}
