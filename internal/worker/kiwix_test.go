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
	c := metadata.Cursor{Offset: 300}
	for i, want := range []string{"count=20&lang=eng&start=0", "count=20&lang=eng&start=20", "count=20&start=300", "count=20&lang=jpn&start=0"} {
		pref := "en"
		if i == 3 {
			pref = "ja"
		}
		url, next, local, err := f.KiwixRequest(c, pref, 20)
		if err != nil || url != f.Endpoint+"?"+want || local != (i != 2) {
			t.Fatal(i, url, err)
		}
		c = next
	}
	result, err := (&catalogAdapter{}).kiwixPage(&sources.Env{}, []byte("<feed/>"), c, true, &sources.Result{})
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
	a := &catalogAdapter{}
	read := func(body string) *sources.Result {
		t.Helper()
		res, err := a.kiwixPage(env, []byte("<feed>"+body+"</feed>"), metadata.Cursor{}, false, &sources.Result{})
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
	if len(r.Candidates) != 1 || len(a.docs) != 1 || len(r.Candidates[0].Meta.Languages) != 2 {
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
	AND l.codes=ARRAY['en','ja'] AND m.provider='direct' AND m.status='active'`).Scan(&n)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
