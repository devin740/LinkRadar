package crawler

import (
	"context"
	"github.com/devin740/LinkRadar/internal/fetch"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestInternationalRotation(t *testing.T) {
	cfg := Config{Seeds: []string{"https://custom.example/"}}
	seen := map[string]int{}
	for i := 0; i < rotationHours; i++ {
		now := time.Unix(int64(i)*3600, 0)
		batch := cfg.seedsAt(now)
		if len(batch) > len(fixedSeeds)+1+(len(registrySeeds)+rotationHours-1)/rotationHours || batch[0] != cfg.Seeds[0] {
			t.Fatal("unexpected seed batch", i)
		}
		for _, raw := range batch {
			seen[raw]++
		}
	}
	for _, raw := range registrySeeds {
		u, err := url.Parse(raw)
		if err != nil || Normalize(nil, raw) != raw || !Crawlable(u) || u.Path != "/" || u.Scheme != "https" || seen[raw] != 1 {
			t.Fatalf("bad rotating domain %s, visits=%d", raw, seen[raw])
		}
	}
	cfg.NoBuiltinSeeds = true
	if !slices.Equal(cfg.seedsAt(time.Now()), cfg.Seeds) {
		t.Fatal("custom-only ignored")
	}
	t.Log(len(fixedSeeds), len(registrySeeds), len(DefaultSeeds))
}

func TestPageLanguagesAndDownloadTitles(t *testing.T) {
	for html, want := range map[string]string{
		`<html lang="pt_br"><title>Livros</title></html>`:   "pt-BR",
		`<meta property="og:locale" content="fr_CA">`:       "fr-CA",
		`<meta http-equiv="Content-Language" content="ar">`: "ar",
		`<body>Эта электронная библиотека предлагает бесплатные книги на русском языке. Вы можете скачать полные тексты произведений русских писателей.</body>`: "ru",
		`<body>新着</body>`: "",
	} {
		doc, _ := goquery.NewDocumentFromReader(strings.NewReader(html))
		if got := readPage(doc).Lang; got != want {
			t.Errorf("%q: %s, want %s", html, got, want)
		}
	}
	if got := Normalize(nil, "https://例え.テスト/"); got != "https://xn--r8jz45g.xn--zckzah/" {
		t.Error(got)
	}
	base, _ := url.Parse("https://example.org/")
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<a href="/Luna.epub">Descargar</a>
      <button data-ed2k="ed2k://|file|Música%20libre.flac|123|0123456789abcdef0123456789abcdef|/">تحميل</button>`))
	cands := pageCandidates(item{URL: base.String(), IsHome: true, Host: "example.org"}, siteInfo{}, pageLinks(base, doc), pageMeta{})
	if len(cands) != 2 || cands[0].Title != "Luna" || cands[1].Title != "Música libre.flac" {
		t.Fatalf("%+v", cands)
	}
}

func TestInternationalExplorationAtHighLoad(t *testing.T) {
	c := Crawler{Pool: testdb.New(t)}
	c.Cfg.Defaults()
	c.Cfg.QueueCap = 100
	c.queueSize.Store(98)
	ctx := context.Background()
	u, _ := url.Parse("https://example.org/")
	id, _, err := c.ensureSite(ctx, u, "seed")
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<a href="/news">Новости</a><a href="/links">Скачать</a><a href="/more">ダウンロード</a><a href="/last">Télécharger</a>`))
	n := c.followLinks(ctx, item{URL: u.String(), Host: HostKey(u), SiteID: id, IsHome: true}, siteInfo{ID: id}, u, doc, &runStats{})
	if n != 2 || c.freeSlots(true) != 0 {
		t.Fatal(n)
	}
	var junk int
	if err := c.Pool.QueryRow(ctx, "select count(*) from crawl_frontier where url like '%/news' or priority<86").Scan(&junk); err != nil || junk != 0 {
		t.Fatal(err, junk)
	}
}

func TestRotationBackpressure(t *testing.T) {
	ctx := context.Background()
	c := Crawler{Pool: testdb.New(t), Cfg: Config{QueueCap: 3}}
	c.Cfg.Defaults()
	if _, err := c.Pool.Exec(ctx, `INSERT INTO crawl_frontier (url,host,priority,depth) VALUES ('https://old.org/1','old.org',60,1),('https://old.org/2','old.org',70,1);
    INSERT INTO sites(host,url) VALUES('pending.org','https://pending.org/')`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := c.prepare(ctx); err != nil {
			t.Fatal(err)
		}
		if n := c.queueSize.Load(); n != 3 {
			t.Fatalf("expected 3 queued, got %d", n)
		}
	}
	c.Cfg.QueueCap = 80000
	c.queueSize.Store(79900)
	if c.followSlots(true) != 0 || c.freeSlots(true) != 100 {
		t.Fatal("large sites can crowd out seeds")
	}
}

func TestCatalogueDistributions(t *testing.T) {
	base, _ := url.Parse("https://example.org/catalog/")
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<head>
 <script type="application/ld+json">{"@graph":[
 {"name":"Données de Lyon","distribution":[{"contentUrl":"../lyon.parquet"},{"contentUrl":"../lyon.parquet"}]},
 {"name":"Słownik","downloadUrl":"slownik.epub"},
 {"downloadURL":"https://user:pass@example.com/x.zip"},{"url":"ignore.zip"},{"downloadUrl":"javascript:alert(1)"},
 {"downloadUrl":"/regular.mp3"}]}</script>
 <script type="application/ld+json">not JSON</script></head>
 <body><a href="/regular.mp3">Regular</a></body>`))
	got := pageLinks(base, doc)
	if len(got) != 3 || got[0].Evidence != "anchor_href" || got[1].Link.Canonical != "https://example.org/lyon.parquet" || got[1].Label != "Données de Lyon" || got[2].Label != "Słownik" {
		t.Fatalf("%+v", got)
	}
}

func TestSourcePageLanguage(t *testing.T) {
	base, _ := url.Parse("https://example.org/")
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<body lang="pl"><a href="slownik.epub">Pobierz plik</a><a aria-label="Hent fil" href="/file"></a></body>`))
	m := readPage(doc)
	cs := pageCandidates(item{Host: "example.org", URL: base.String(), IsHome: true}, siteInfo{}, pageLinks(base, doc), m)
	if len(cs) != 1 || cs[0].Title != "slownik" || cs[0].Meta.PageLanguage != "pl" || !downloadTarget(base, doc.Find("a").Last()) {
		t.Fatal(cs)
	}
}

func TestI11StructuredAttachments(t *testing.T) {
	base, _ := url.Parse("https://www.stat.go.jp/works")
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<script type="application/ld+json">{"name":"令和統計","distribution":[{"contentUrl":"report.pdf"},{"downloadUrl":"data.csv"},{"contentUrl":"download"},{"contentUrl":"login.pdf"},{"contentUrl":"privacy.pdf"},{"contentUrl":"bad.csv"},{"contentUrl":"expired.csv?signature=secret"},{"contentUrl":"https://other.invalid/data.csv"}]}</script>`))
	calls := 0
	got := pageLinks(base, doc, func(u *url.URL) *fetch.Response {
		calls++
		res := &fetch.Response{Status: 200, Body: []byte("a,b\n1,2"), ContentType: "text/csv"}
		switch u.Path {
		case "/report.pdf":
			res.ContentType = "application/pdf"
			res.Body = []byte("%PDF-1.4")
		case "/download":
			res.Header = http.Header{"Content-Disposition": {"attachment; filename=more.csv"}}
		case "/bad.csv":
			res.Body = []byte("<html>bad</html>")
		}
		return res
	})
	if calls != 4 || len(got) != 3 {
		t.Fatal(calls, got)
	}
	for _, f := range got {
		if f.Evidence != "verified_distribution" {
			t.Fatal(f)
		}
	}
}
