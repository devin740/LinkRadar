package worker

import (
	"encoding/json"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/metadata"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
	"strings"
	"testing"
)

func TestOPDSRotation(t *testing.T) {
	f, _ := metadata.Find("meta-kiwix")
	f.Endpoint = "https://catalog.example/api"
	c := metadata.Cursor{Offset: 300}
	for i, want := range []string{"count=20&lang=eng&start=0", "count=20&lang=eng&start=20", "count=20&start=300", "count=20&lang=jpn&start=0"} {
		pref := "en"
		if i == 3 {
			pref = "ja"
		}
		url, next, local, err := f.DistributionRequest(c, pref, 20)
		if err != nil || url != f.Endpoint+"?"+want || (local == metadata.PreferredPage) != (i != 2) {
			t.Fatal(i, url, err)
		}
		c = next
	}
	result, err := (&catalogAdapter{feed: f}).distributionPage(&sources.Env{}, []byte("<feed/>"), c, metadata.PreferredPage, &sources.Result{})
	c = metadata.Cursor{} // each worker run decodes the persisted cursor from scratch
	if err != nil || json.Unmarshal(result.Cursor, &c) != nil || c.PreferredOffset != 0 || c.Offset != 320 || c.PreferredTurns != 2 {
		t.Fatal(c, err)
	}
}

func TestOPDSOnlyPublisherDeclaredDistributions(t *testing.T) {
	env := &sources.Env{Source: sources.Source{ID: "meta-kiwix"}}
	const entry = `<entry><title>Orbital mechanics</title><language>eng,jpn,eng</language>
	<link href="https://browse.library.kiwix.org/content/orbit_2026-10"/>
	<link rel="http://opds-spec.org/acquisition/open-access" type="application/x-zim" href="https://lb.download.kiwix.org/zim/books/orbit_2026-10.zim.meta4"/></entry>`
	f, _ := metadata.Find("meta-kiwix")
	f.Endpoint = "https://catalog.example/api"
	a := &catalogAdapter{feed: f}
	read := func(body string) *sources.Result {
		t.Helper()
		res, err := a.distributionPage(env, []byte("<feed>"+body+"</feed>"), metadata.Cursor{}, metadata.GlobalPage, &sources.Result{})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for _, bad := range []string{
		strings.Replace(entry, "lb.download.kiwix.org", "other.example", 1),
		strings.Replace(entry, "open-access", "preview", 1),
		strings.Replace(entry, "orbit_2026-10.zim", "different.zim", 1),
		strings.Replace(entry, "/books/", "/../", 1),
		strings.Replace(entry, ".zim.meta4", ".zim.meta4?token=x", 1),
	} {
		if res := read(bad); len(res.Candidates) > 0 || len(a.docs) != 1 {
			t.Fatal(res)
		}
	}
	if _, err := metadata.ParseKiwix([]byte("<feed><entry>")); err == nil {
		t.Fatal("truncated XML accepted")
	}
	r := read(entry + entry)
	if len(r.Candidates) != 1 || len(a.docs) != 1 || len(r.Candidates[0].Meta.Languages) != 1 || r.Candidates[0].Meta.Languages[0].Aspect != "catalog" {
		t.Fatal(r)
	}
	ctx := t.Context()
	db := testdb.New(t)
	p := ingest.New(db, ingest.Options{AutoPublish: true, HideAdult: true})
	if err := p.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		p.IngestBatch(ctx, r.Candidates)
	}
	var n int
	err := db.QueryRow(ctx, `SELECT count(*) FROM resources r JOIN resource_languages l ON r.id=l.resource_id
	JOIN resource_links m ON m.resource_id=r.id WHERE r.status='published' AND r.search_tsv @@ 'orbital'::tsquery
	AND cardinality(l.codes)=0 AND r.meta->'languages' @> '[{"aspect":"catalog","language":"mul","source":"opds_language"}]' AND m.provider='direct' AND m.status='active'`).Scan(&n)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestEnglishAndWorldwideRotation(t *testing.T) {
	f, _ := metadata.Find("meta-kiwix")
	f.Endpoint = "https://catalog.example/api"
	c := metadata.Cursor{Offset: 40}
	for i, want := range []string{"lang=jpn&start=0", "lang=jpn&start=10", "lang=eng&start=0", "count=10&start=40", "lang=jpn&start=20", "lang=jpn&start=30", "lang=eng&start=10"} {
		u, next, _, err := f.DistributionRequest(c, "ja", 10)
		if err != nil || !strings.HasSuffix(u, want) {
			t.Fatal(i, u, err)
		}
		c = next
	}
	c.Rewind(metadata.EnglishPage)
	if c.EnglishOffset != 0 || c.Offset != 50 || c.PreferredOffset != 40 {
		t.Fatal(c)
	}
}

func TestLibriVoxOnlyExplicitDownloads(t *testing.T) {
	f, err := metadata.Find("meta-librivox")
	if err != nil {
		t.Fatal(err)
	}
	uri, c, lane, err := f.DistributionRequest(metadata.Cursor{Offset: 30}, "ja", 10)
	if err != nil || !strings.Contains(uri, "offset=30") || lane != metadata.GlobalPage || c.Offset != 40 {
		t.Fatal(uri, c, err)
	}
	const book = `{"books":[{"title":"Count of Monte Cristo","language":"English","url_librivox":"https://librivox.org/a/","url_zip_file":"https://archive.org/compress/cristo/formats=64KBPS MP3&file=/cristo.zip"}]}`
	for i, s := range []string{book, strings.Replace(book, "cristo.zip", "other.zip", 1), strings.Replace(book, "archive.org", "bad.example", 1), strings.Replace(book, "cristo.zip", "../cristo.zip", 1), strings.Replace(book, "cristo.zip", "cristo.zip?token=x", 1)} {
		a := catalogAdapter{feed: f}
		res, err := a.distributionPage(&sources.Env{Source: sources.Source{ID: "meta-librivox"}}, []byte(s), c, lane, &sources.Result{})
		if err != nil || len(a.docs) != 1 || a.docs[0].Language != "en" || (len(res.Candidates) > 0) != (i == 0) {
			t.Fatal(i, err, res)
		}
	}
	if _, err := f.Distributions([]byte(`{"error":"retry later"}`)); err == nil {
		t.Fatal("unexpected error became an empty page")
	}
}
