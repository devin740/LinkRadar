package crawler

import (
	"slices"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestAudioWorkLanguages(t *testing.T) {
	const id = "11223344556677889900112233445566"
	const page = bookHome + "zh/audiobook/" + id + "/Stories"
	const declaration = `<script type="application/ld+json">{
   "@type":["Audiobook","Book"], "name":"Stories", "url":"https://www.books.example/audiobook/` + id + `/Stories",
   "sameAs":["https://archive.org/details/stories_101_librivox"],
   "inLanguage":["English","en-US",{"@type":"Language","name":"French"}]}</script>`
	const links = `<a href="https://archive.org/download/stories_101_librivox/one.mp3">Track one</a>
 <a href="https://archive.org/download/stories_101_librivox/two.mp3">Track two</a>
 <a href="https://archive.org/download/stories_101_librivox_2/alt.mp3">Unrelated</a>`
	candidates := directoryCandidates(t, page, declaration+links)
	if len(candidates) != 3 {
		t.Fatalf("found %d records", len(candidates))
	}
	db := testdb.New(t)
	p := ingest.New(db, ingest.Options{AutoPublish: true})
	for _, v := range candidates {
		if strings.Contains(v.Links[0].URI, "/alt.") {
			if len(v.Meta.Languages) != 0 {
				t.Fatal("unrelated audio inherited the page declaration")
			}
			continue
		}
		if len(v.Meta.Languages) != 2 || v.Meta.Languages[0].Aspect != "audio" || !strings.HasPrefix(v.Title, "Stories · ") {
			t.Fatalf("%s %+v", v.Title, v.Meta.Languages)
		}
		res, err := p.Ingest(t.Context(), v)
		if err != nil {
			t.Fatal(err)
		}
		var codes []string
		if err = db.QueryRow(t.Context(), "select codes from resource_languages where resource_id=$1", res.ResourceID).Scan(&codes); err != nil || !slices.Equal(codes, []string{"en", "fr"}) {
			t.Fatal(codes, err)
		}
	}
	for _, wrong := range []string{strings.Replace(declaration, id, strings.Repeat("0", 32), 1), strings.Replace(declaration, "archive.org/", "archive.org.invalid/", 1), strings.Replace(declaration, "Audiobook", "WebPage", 1)} {
		for _, v := range directoryCandidates(t, page, wrong+links) {
			if len(v.Meta.Languages) > 0 {
				t.Fatal("accepted unrelated or undeclared language")
			}
		}
	}
}

func TestBookFrontierLimits(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	c := &Crawler{Pool: db, Cfg: Config{QueueCap: 1000, Seeds: []string{bookHome}}}
	_, err := db.Exec(ctx, `INSERT INTO sites(host,url,status,lang,resource_pages) VALUES ('books.example','https://www.books.example/','ok','en',12);
 INSERT INTO crawl_frontier(url,host,site_id,is_home,priority,state,found_links,fetched_at)
 SELECT CASE WHEN k=0 THEN url ELSE url||'audiobook/'||k END,host,id,k=0,80,'done',k,now()-interval '1 hour'
 FROM sites,generate_series(0,15) k WHERE host='books.example'`)
	if err != nil {
		t.Fatal(err)
	}
	c.queueSize.Store(999)
	if err = c.prepareBooks(ctx); err != nil || c.queueSize.Load() != 999 {
		t.Fatal(err)
	}
	c.queueSize.Store(970)
	if err = c.prepareBooks(ctx); err != nil || c.queueSize.Load() != 974 {
		t.Fatal(err, c.queueSize.Load())
	}
	var queued int
	if err = db.QueryRow(ctx, `SELECT count(*) FROM crawl_frontier WHERE state='queued'`).Scan(&queued); err != nil || queued != 4 {
		t.Fatal(queued, err)
	}
}

func TestBookRepairsDoNotCrowdOutFreshWorks(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	c := &Crawler{Pool: db, Cfg: Config{QueueCap: 1000, Seeds: []string{bookHome}}}
	_, err := db.Exec(ctx, `INSERT INTO sites(host,url,status,resource_pages) VALUES ('books.example','https://www.books.example/','ok',30);
 INSERT INTO crawl_frontier(url,host,site_id,is_home,priority,state,found_links,fetched_at,next_at)
 SELECT url||'audiobook/'||k,host,id,false,84,CASE WHEN k=0 THEN 'queued' ELSE 'done' END,
  8, CASE WHEN k>0 THEN now()-interval '1 hour' END,now()
 FROM sites,generate_series(0,20) k WHERE host='books.example'`)
	if err != nil {
		t.Fatal(err)
	}
	c.queueSize.Store(1)
	for range 3 {
		if err := c.prepareBooks(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var n, fresh int
	if err := db.QueryRow(ctx, `SELECT count(*), count(*) FILTER(WHERE fetched_at IS NULL)
 FROM crawl_frontier WHERE host='books.example' AND state='queued'`).Scan(&n, &fresh); err != nil || n != 2 || fresh != 1 || c.queueSize.Load() != 2 {
		t.Fatal(n, fresh, c.queueSize.Load(), err)
	}
}

func TestBookSitemapRotation(t *testing.T) {
	shards := []string{"/sitemap_audiobook_1.xml.gz", "/sitemap_audiobook_2.xml.gz", "/sitemap_audiobook_3.xml.gz", "/sitemap_ebook_1.xml.gz"}
	for i := range shards {
		order := bookSitemapOrder(shards, int64(i))
		if order[len(order)-1] != shards[i] {
			t.Fatalf("turn %d: %v", i, order)
		}
	}
}

func TestBookLanguageDoesNotLeakAcrossEditions(t *testing.T) {
	const page = bookHome + "ebook/11223344556677889900112233445566/Post"
	const schema = `<script type="application/ld+json">{"@type":"Book","name":"Post","url":"` + page + `","inLanguage":["English"]}</script>`
	const file = `<a href="/pg/42/pg42-images.epub">EPUB</a>`
	cs := directoryCandidates(t, page, schema+file)
	if len(cs) != 1 || len(cs[0].Meta.Languages) != 1 || cs[0].Meta.Languages[0].Language != "en" {
		t.Fatal("missing declared ebook language")
	}
	for _, c := range directoryCandidates(t, page, schema+file+strings.ReplaceAll(file, "42", "43")) {
		if len(c.Meta.Languages) > 0 {
			t.Fatal("ambiguous ebook match")
		}
	}
}

func TestProvenSitesConsumeOneQueue(t *testing.T) {
	batches := []siteBatch{{host: "a", urls: []string{"one", "two"}, proven: true}, {host: "b", urls: []string{"three"}}}
	ordinary := siteRotation{batches: batches}
	focused := siteRotation{batches: batches[:1]}
	if _, raw := focused.next([]string{"a"}); raw != "" {
		t.Fatal("blocked site")
	}
	if _, raw := focused.next(nil); raw != "one" {
		t.Fatal(raw)
	}
	if _, raw := ordinary.next(nil); raw != "two" {
		t.Fatal(raw)
	}
	if _, raw := focused.next(nil); raw != "" {
		t.Fatal("reused URL")
	}
	if _, raw := ordinary.next(nil); raw != "three" {
		t.Fatal(raw)
	}
}

func TestBookSchedulingUsesWorkTitleOnly(t *testing.T) {
	const title = "audiobook/11223344556677889900112233445566/"
	en := bookHome + "de/" + title + "The%20Book%20of%20Birds"
	de := bookHome + title + "Die%20Geschichte%20der%20Musik"
	unknown := bookHome + "en/" + title + "1984"
	b := siteBatch{host: "books.example", urls: []string{unknown, en, de}}
	b.preferWorkTitles("de")
	if !slices.Equal(b.urls, []string{de, en, unknown}) {
		t.Fatal(b.urls)
	}
	b.preferWorkTitles("en")
	if !slices.Equal(b.urls, []string{en, de, unknown}) {
		t.Fatal(b.urls)
	}
}

const bookHome = "https://www.books.example/"
