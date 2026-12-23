package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestWorkWindow(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	s, e := New(pool, &config.Config{})
	if e != nil {
		t.Fatal(e)
	}
	_, e = pool.Exec(ctx, `INSERT INTO resources(title,origin_source,category,meta,search_tsv,manual_locks)
 SELECT 'Island Chapter '||i,'audio','book','{"author":"X","version":"3","title_language":"en"}',to_tsvector('simple','Island Chapter '||i),
 CASE WHEN i=3 THEN ARRAY['title'] ELSE '{}'::text[] END FROM unnest(ARRAY[3,2,10,1]) i;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri)
 SELECT id,'direct',id::text,'example','example' FROM resources`)
	if e != nil {
		t.Fatal(e)
	}
	f := Filter{Query: "Island", Group: true, PerPage: 1, Public: true}
	var cards []Card
	for page := 1; page <= 2; page++ {
		f.Page = page
		l, e := s.list(ctx, f)
		if e != nil {
			t.Fatal(e)
		}
		if l.Total != 4 || l.Groups != 2 || l.Pages != 2 || l.LinkCount != 4 || len(l.Cards) != 1 {
			t.Fatalf("%+v", l)
		}
		cards = append(cards, l.Cards...)
	}
	if cards[0].ID == cards[1].ID {
		t.Fatal("unstable page")
	}
	members := cards[0].Members
	if len(members) == 0 {
		members = cards[1].Members
	}
	if len(members) != 3 || members[1].Title != "Island Chapter 2" || members[2].Title != "Island Chapter 10" {
		t.Fatal(members)
	}
	f.Query = "Island Chapter 2"
	f.Page = 1
	l, e := s.list(ctx, f)
	if e != nil || len(l.Cards) == 0 || l.Cards[0].Title != "Island Chapter 2" || len(l.Cards[0].Members) != 0 {
		t.Fatal(e, l)
	}
}

func TestPublicFetchRedaction(t *testing.T) {
	for _, v := range []string{"https://user:pass@example.com/share/secret?token=value#id", "https://example.com/?key=private"} {
		if shortURL(v) != "example.com" {
			t.Fatal("sensitive address exposed")
		}
	}
	if shortURL("://bad%zz") != "—" {
		t.Fatal("invalid URL exposed")
	}
}

func TestHomeRecentCount(t *testing.T) {
	p := testdb.New(t)
	s, err := New(p, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Exec(t.Context(), `INSERT INTO resources(title,status) SELECT 'New item '||i,'published' FROM generate_series(1,41)i;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri) SELECT id,'direct',id::text,'example','example' FROM resources`); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.handleHome(w, httptest.NewRequest("GET", "/", nil))
	if n := strings.Count(w.Body.String(), `<li class="res-card">`); w.Code != 200 || n != 30 {
		t.Fatalf("status=%d cards=%d", w.Code, n)
	}
}

func TestHomeFillsAfterGrouping(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	s, err := New(pool, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO resources(title,origin_source,category,meta,search_tsv)
 SELECT CASE WHEN i<=45 THEN 'Guide '||i ELSE 'Island Chapter '||i END,'audio','book',
 '{"author":"X","version":"3","title_language":"en"}',to_tsvector('simple','guide')
 FROM generate_series(1,165) i ORDER BY i;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri)
 SELECT id,'direct',id::text,'example','example' FROM resources`)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Cookie", "lr-lang=en; lr-guided=1")
	s.Handler().ServeHTTP(w, r)
	body := w.Body.String()
	if n := strings.Count(body, `class="rc-title"`); n != 30 || strings.Count(body, `class="work-members"`) != 1 {
		t.Fatalf("HTTP %d, got %d cards, expected one grouped book and 29 other works", w.Code, n)
	}
}

func TestHomePreviewVisibility(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{HideAdult: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO resources(title,category,status) VALUES
 ('dead','book','published'), ('mixed','book','published'), ('age restricted','adult','published'), ('no links','book','published');
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 SELECT id,'direct',title,'example','raw','invalid' FROM resources WHERE title IN ('dead','mixed');
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 SELECT id,'direct','mirror','example','raw','unchecked' FROM resources WHERE title='mixed'`)
	if err != nil {
		t.Fatal(err)
	}
	for _, sort := range []string{"updated", "language"} {
		f := Filter{HomePreview: true, Public: true, Sort: sort, Group: sort == "language", PerPage: 8}
		got, err := s.list(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Cards) != 2 {
			t.Fatalf("%s returned %d cards", sort, len(got.Cards))
		}
		for _, c := range got.Cards {
			if (c.Title != "mixed" && c.Title != "no links") || c.ID == 0 || c.Updated.IsZero() {
				t.Fatalf("%s: unexpected preview %v", sort, c)
			}
		}
	}
}

func TestSoftwareVersionDiversity(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	s, err := New(pool, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO resources(title,category,created_at) SELECT 'App '||i,'linux',now()-'1 day'::interval FROM generate_series(1,47) i;
 INSERT INTO resources(title,category) SELECT 'go1.'||(i/100)||'.'||(i%100)||'.linux-amd64.tar.gz','linux' FROM generate_series(2100,1,-1) i;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri) SELECT id,'direct',id::text,'example','example' FROM resources`)
	if err != nil {
		t.Fatal(err)
	}
	f := Filter{Category: "software", Group: true, Public: true, PerPage: 24, BrowseCategory: true, Sort: "language", Language: "zh"}
	seen := map[int64]bool{}
	var goTitles []string
	for f.Page = 1; f.Page <= 2; f.Page++ {
		got, e := s.list(ctx, f)
		if e != nil {
			t.Fatal(e)
		}
		if got.Total != 2147 || len(got.Cards) != 24 {
			t.Fatalf("total %d cards %d", got.Total, len(got.Cards))
		}
		for _, c := range got.Cards {
			if seen[c.ID] {
				t.Fatal("repeated", c.ID)
			}
			seen[c.ID] = true
			if strings.HasPrefix(c.Title, "go1.") {
				goTitles = append(goTitles, c.Title)
			}
		}
	}
	if len(goTitles) != 1 || goTitles[0] != "go1.21.0.linux-amd64.tar.gz" {
		t.Fatal(goTitles)
	}
}
