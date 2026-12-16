package crawler

import (
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/testdb"
)

const catalogHTML = `<ol>
<li><p><a name="intro"></a><strong>Introduction to Algebra</strong><br>Formats:
 <a href="/intro.epub">.epub</a> <a href="/intro.mobi">.mobi</a></p></li>
<li><p><strong><a name="second"></a>Second Book</strong><br>
 <a href="/second.epub">.epub</a></p></li>
<li><a href="/The%20Open%20Book.epub">.epub</a></li>
<li><a href="/.mobi">.mobi</a></li>
</ol>`

func TestCatalogRowsAndFormats(t *testing.T) {
	u, _ := url.Parse("https://example.org/download/")
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(catalogHTML))
	if err != nil {
		t.Fatal(err)
	}
	cs := pageCandidates(item{URL: u.String(), Host: u.Host, IsHome: true}, siteInfo{}, linkid.ExtractPage(doc.Selection, u), pageMeta{})
	if len(cs) != 3 || cs[0].Title != "Introduction to Algebra" || len(cs[0].Links) != 2 || cs[1].Title != "Second Book" || !strings.Contains(cs[2].Title, "Open Book") {
		t.Fatalf("%+v", cs)
	}
}

func TestRepairCatalog(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	const page = "https://example.org/download/"
	p := ingest.New(pool, ingest.Options{AutoPublish: true})
	if err := p.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"intro.epub", "intro.mobi", "second.epub"} {
		_, err := p.Ingest(ctx, ingest.Candidate{Title: file[strings.LastIndex(file, "."):], PageURL: page, SourceID: "web:example.org", ItemKey: file, Links: []ingest.CandidateLink{{URI: "https://example.org/" + file}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE resources SET manual_locks=ARRAY['title'] WHERE origin_key='second.epub'`); err != nil {
		t.Fatal(err)
	}
	for _, run := range []struct {
		page string
		want int
	}{{page + "other", 0}, {page, 2}, {page, 0}} {
		n, err := RepairCatalog(ctx, pool, run.page, strings.NewReader(catalogHTML))
		if err != nil || n != run.want {
			t.Fatalf("got %d, want %d: %v", n, run.want, err)
		}
	}
	var good, locked int
	err := pool.QueryRow(ctx, `select count(*) filter(where title='Introduction to Algebra' and search_tsv @@ to_tsquery('simple','algebra') and 'en'=ANY(codes)), count(*) filter(where title='.epub') from resources join resource_languages on resource_id=id`).Scan(&good, &locked)
	if err != nil || good != 2 || locked != 1 {
		t.Fatalf("reindexed %d, locked %d: %v", good, locked, err)
	}
}

func TestFormatLinkUsesOwnTableCell(t *testing.T) {
	u, _ := url.Parse("https://example.org/")
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<table><tr><td>1</td><td>1. Intro to Algebra<br><a href="/first.epub">.epub</a></td><td><b>Linear Algebra</b><br><a href="/second.mobi">.mobi</a></td></tr></table>`))
	cs := pageCandidates(item{URL: u.String(), Host: u.Host, IsHome: true}, siteInfo{}, pageLinks(u, doc), pageMeta{})
	if len(cs) != 2 || !strings.Contains(cs[0].Title, "Intro to Algebra") || cs[1].Title != "Linear Algebra" {
		t.Fatal(cs)
	}
}
