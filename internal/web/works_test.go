package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestEditionBoundaries(t *testing.T) {
	a := workItem{title: "Treasure Island (version 5) · treasureisland 31 stevenson 64kb", source: "audio", lang: "en"}
	k, n, ch := a.identity()
	if k == "" || !ch || n != 31 {
		t.Fatal(k, n)
	}
	b := a
	b.title = strings.Replace(a.title, "31", "02", 1)
	if other, seq, _ := b.identity(); other != k || seq != 2 {
		t.Fatal(other)
	}
	for _, change := range []func(*workItem){
		func(w *workItem) { w.lang = "ja" }, func(w *workItem) { w.locked = true }, func(w *workItem) { w.source = "other" },
		func(w *workItem) { w.title = strings.Replace(w.title, "version 5", "version 2", 1) },
		func(w *workItem) { w.title = strings.Replace(w.title, "stevenson", "jones", 1) },
	} {
		c := b
		change(&c)
		if other, _, _ := c.identity(); other == k {
			t.Fatal(c)
		}
	}
	for _, title := range []string{"Island Chapter 3", "Island Chapter 4", "島 第5章"} {
		if k, _, _ := (workItem{title: title, source: "audio", lang: "en"}).identity(); k != "" {
			t.Fatal(k)
		}
	}
}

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
	f := Filter{Query: "Island", group: true, PerPage: 1, Public: true}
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
		f := Filter{homePreview: true, Public: true, Sort: sort, group: sort == "language", PerPage: 8}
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
