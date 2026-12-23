package crawler

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func directoryCandidates(t *testing.T, raw, body string) []ingest.Candidate {
	t.Helper()
	base, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return pageCandidates(item{URL: raw, Host: HostKey(base)}, siteInfo{}, pageLinks(base, doc), readPage(doc))
}

func TestPublisherLanguageIndex(t *testing.T) {
	db := testdb.New(t)
	p := ingest.New(db, ingest.Options{AutoPublish: true})
	for _, raw := range publisherPages {
		u, _ := url.Parse(raw)
		// Manifests have dedicated parsers and are intentionally rejected by the HTML spider.
		manifest := worldIndexes[raw] != nil || raw == aozora || raw == fdroid || publicIndexes[raw] != nil || raw == pgBooks || raw == pieces || raw == ocw || raw == rfcs || raw == fedora || raw == cran
		if u == nil || u.Host == "" || u.Scheme != "https" || u.User != nil || (!manifest && (Normalize(nil, raw) == "" || !Crawlable(u))) {
			t.Errorf("unreachable seed %s", raw)
		}
	}
	for _, e := range editions {
		for raw, body := range map[string]string{
			"https://dumps.wikimedia.org/" + e.code + "wiki/latest/":             fmt.Sprintf(`<a href="%swiki-latest-pages-articles.xml.bz2">articles…</a><a href="history.sql.gz">log</a>`, e.code),
			"https://downloads.tatoeba.org/exports/per_language/" + e.iso3 + "/": fmt.Sprintf(`<a href="%s_sentences.tsv.bz2">Download</a><a href="eng-ita_links.tsv.bz2">IDs</a>`, e.iso3),
		} {
			c := directoryCandidates(t, raw, body)
			if len(c) != 1 || len(c[0].Meta.Languages) != 1 || c[0].Meta.Languages[0].Language != e.code {
				t.Errorf("%s: %+v", raw, c)
				continue
			}
			res, err := p.Ingest(t.Context(), c[0])
			var codes []string
			if err != nil || res.ResourceID == 0 {
				t.Errorf("ingest %s %v %v", raw, res, err)
				continue
			}
			if err = db.QueryRow(t.Context(), `SELECT codes FROM resource_languages where resource_id=$1`, res.ResourceID).Scan(&codes); err != nil || len(codes) != 1 || codes[0] != e.code {
				t.Errorf("%s: %v %v", raw, codes, err)
			}
		}
	}
}

func TestPublisherCapIncludesLateAlphabet(t *testing.T) {
	var body strings.Builder
	for i := range 80 {
		fmt.Fprintf(&body, `<a href="wikipedia_ar_all_%d.zim">short…</a>`, i)
	}
	body.WriteString(`<a href="wikipedia_th_all_2026.zim">short…</a>`)
	c := directoryCandidates(t, "https://lb.download.kiwix.org/zim/wikipedia/", body.String())
	if len(c) != 60 || c[0].Title != "wikipedia_th_all_2026.zim" {
		t.Fatalf("got %d results", len(c))
	}
}

func TestDistributionLanguageNotPageLanguage(t *testing.T) {
	c := directoryCandidates(t, "https://example.org/works", `<html lang="fr"><head><title>Works</title></head><body>
 <a href="/guide.epub">Handbook</a>
 <script type="application/ld+json">{"@type":"WebPage","inLanguage":"fr","mainEntity":[
 {"name":"Handbook","inLanguage":"pt-BR","encoding":{"contentUrl":"/guide.epub"}},
 {"name":"Algebra","inLanguage":"ja","downloadUrl":"/math.epub"},
 {"name":"Words","downloadUrl":"/lexicon.epub"}]}</script></body></html>`)
	if len(c) != 3 {
		t.Fatalf("got %d items", len(c))
	}
	for i, lang := range []string{"pt", "ja", ""} {
		got := ""
		if len(c[i].Meta.Languages) > 0 {
			got = c[i].Meta.Languages[0].Language
		}
		if got != lang {
			t.Errorf("item %d got %q want %q", i, got, lang)
		}
	}
}

func TestKiwixMagnetEvidence(t *testing.T) {
	base, _ := url.Parse("https://lb.download.kiwix.org/zim/wikisource/")
	file := "wikisource_en_all_nopic_2026-09.zim"
	c := directoryCandidates(t, base.String(), `<a href="`+file+`">text</a>`)
	if len(c) != 1 {
		t.Fatal(len(c))
	}
	body := "magnet:?xt=urn:btih:" + strings.Repeat("a", 40) + "&dn="
	resp := &fetch.Response{Status: 200, ContentType: "text/plain", Body: []byte(body + "other.zim")}
	probe := func(u *url.URL) *fetch.Response {
		if u.String() != base.String()+file+".magnet" {
			t.Fatal(u)
		}
		return resp
	}
	addKiwixMagnets(base, c, probe, 1)
	if len(c[0].Links) != 1 {
		t.Fatal("unrelated magnet attached")
	}
	resp.Body = []byte(body + file)
	addKiwixMagnets(base, c, probe, 1)
	if len(c[0].Links) != 2 {
		t.Fatal("verified magnet missing")
	}
}

func TestPublisherQueueUnderBackpressure(t *testing.T) {
	ctx := t.Context()
	c := Crawler{Pool: testdb.New(t), Cfg: Config{Seeds: DefaultSeeds}}
	c.Cfg.Defaults()
	n := len(c.Cfg.seedsAt(time.Now())) + 100
	c.Cfg.QueueCap = n + 3
	_, err := c.Pool.Exec(ctx, `INSERT INTO crawl_frontier(url,host,depth,priority) SELECT 'https://old.example/'||i,'old.example',0,100 FROM generate_series(1,$1::int) i`, n)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.prepare(ctx); err != nil {
		t.Fatal(err)
	}
	var got int
	if err := c.Pool.QueryRow(ctx, `SELECT count(*) FROM crawl_frontier WHERE priority>100`).Scan(&got); err != nil || got != 3 || int(c.queueSize.Load()) != n+3 {
		t.Fatal(err, got, c.queueSize.Load())
	}
}

func TestParallelTextHasBothLanguages(t *testing.T) {
	c := directoryCandidates(t, "https://www.manythings.org/anki/", `<a href="tha-eng.zip">tha-eng.zip</a>`)
	if len(c) != 1 || len(c[0].Meta.Languages) != 2 || c[0].Meta.Languages[0].Language != "th" || c[0].Meta.Languages[1].Language != "en" {
		t.Fatal(c)
	}
}
