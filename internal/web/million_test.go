package web

import (
	"github.com/devin740/LinkRadar/internal/testdb"
	"os"
	"testing"
	"time"
)

// Opt in on a disposable PostgreSQL host. testdb creates and drops its own database.
func TestMillionListings(t *testing.T) {
	if os.Getenv("LR_MILLION") != "1" {
		t.Skip("set LR_MILLION=1 and TEST_DATABASE_URL")
	}
	p := testdb.New(t)
	ctx := t.Context()
	for _, stmt := range []string{
		`INSERT INTO resources(title,category,created_at,search_tsv,meta)
 SELECT title, CASE WHEN i%10=0 THEN 'dataset' ELSE 'uncategorized' END,now()-i*interval '1 second',to_tsvector('simple',title),'{"page_language":"en"}' FROM
 (SELECT i, CASE WHEN i%50=0 THEN 'Linux ' WHEN i%101=0 THEN 'Ubuntu ' ELSE 'Data ' END||i AS title FROM generate_series(1,1000000) i) input`,
		`INSERT INTO resource_languages SELECT id, ARRAY['en'] FROM resources`,
		`INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri) SELECT id,'direct',id::text,'https://example.org/'||id,'https://example.org/'||id FROM resources`,
		"ANALYZE resources", "ANALYZE resource_links", "ANALYZE resource_languages",
	} {
		if _, err := p.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{Pool: p}
	for _, f := range []Filter{{Query: "Linux", Language: "en"}, {Category: "dataset", BrowseCategory: true, Sort: "language", Language: "en"}, {Category: "dataset", BrowseCategory: true, Page: 3000, Sort: "new"}} {
		for range 3 {
			start := time.Now()
			l, err := s.list(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			want := 100000
			if f.Query != "" {
				want = 2000
			}
			if len(l.Cards) != 24 || l.Total != want {
				t.Fatalf("total %d, cards %d", l.Total, len(l.Cards))
			}
			t.Logf("%s %s page=%d total=%d first=%d took=%v", f.Query, f.Category, l.Page, l.Total, l.Cards[0].ID, time.Since(start))
		}
	}
}
