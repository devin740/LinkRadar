package web

import (
	"fmt"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

func TestLanguageOrdering(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	titles := []string{"Ubuntu manual", "Ubuntu manuel", "Ubuntu の使い方", "Ubuntu 中文教程"}
	for i, lang := range []string{"en-US", "fr", "", ""} {
		_, err := db.Exec(ctx, `INSERT INTO resources(title,name_key,status,meta,search_tsv,created_at)
   VALUES ($1,$1,'published',jsonb_build_object('page_language',$2::text),to_tsvector('simple',$1),now()+$3*interval '1 day')`, titles[i], lang, i)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		lang, query, sort string
		first             int
	}{
		{"en", "Ubuntu", "relevance", 0}, {"fr", "Ubuntu", "", 1}, {"en", "Ubuntu", "new", 3},
		{"en", "", "language", 0}, {"fr", "", "language", 1}, {"ja", "", "language", 2}, {"zh-TW", "", "language", 3},
	} {
		t.Run(fmt.Sprintf("%s/%s/%s", tc.lang, tc.query, tc.sort), func(t *testing.T) {
			seen := map[string]bool{}
			for p := 1; p <= 2; p++ {
				l, err := s.list(ctx, Filter{Query: tc.query, Language: tc.lang, Sort: tc.sort, PerPage: 2, Page: p, BrowseCategory: tc.query == ""})
				if err != nil {
					t.Fatal(err)
				}
				if l.Total != 4 || len(l.Cards) != 2 || (p == 1 && l.Cards[0].Title != titles[tc.first]) {
					t.Fatal("unexpected ordering", l.Total, l.Cards)
				}
				for _, c := range l.Cards {
					if seen[c.Title] {
						t.Fatal("duplicate result", c.Title)
					}
					seen[c.Title] = true
				}
			}
		})
	}
	if _, err := db.Exec(ctx, `INSERT INTO resources(title,name_key,status,search_tsv) VALUES ('Ubuntu','exact','published',to_tsvector('simple','Ubuntu')),('other','body','published',to_tsvector('simple','Ubuntu'))`); err != nil {
		t.Fatal(err)
	}
	l, err := s.list(ctx, Filter{Query: "Ubuntu", Language: "fr"})
	if err != nil || len(l.Cards) != 6 || l.Cards[0].Title != "Ubuntu" || l.Cards[5].Title != "other" {
		t.Fatalf("exact/literal/body ranking: %v %+v", err, l)
	}
}

func TestWorkDiversityAndOrdering(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	titles := []string{"Ubuntu ISO", "Ubuntu · chapter 1", "Ubuntu · chapter 2", "Complete Ubuntu guide", "Ubuntu ISO", "Linux"}
	for i, title := range titles {
		if _, err := db.Exec(ctx, `INSERT INTO resources(title,name_key,status,search_tsv) VALUES ($1,$2,'published',to_tsvector('simple','Ubuntu'))`, title, fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[int64]bool{}
	for page := 1; page <= 2; page++ {
		l, err := s.list(ctx, Filter{Query: "Ubuntu", PerPage: 3, Page: page})
		if err != nil {
			t.Fatal(err)
		}
		if len(l.Cards) != 3 || l.Total != 6 || page == 1 && l.Cards[2].Title != "Complete Ubuntu guide" || page == 2 && l.Cards[2].Title != "Linux" {
			t.Fatal(l.Cards)
		}
		for _, card := range l.Cards {
			if seen[card.ID] {
				t.Fatal(card)
			}
			seen[card.ID] = true
		}
	}
}

func TestDiversePrefixMatchesFullWindow(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	// The first page can be filled from the preview. The next pages must
	// reach beyond a run of chapters to surface the oldest distinct titles.
	_, err = db.Exec(ctx, `INSERT INTO resources(title,name_key,status,search_tsv,content_updated_at)
 SELECT 'Archive ' || CASE WHEN i BETWEEN 11 AND 90 THEN 'story · ' ELSE 'book ' END || i,
  'fixture-' || i, 'published', to_tsvector('simple','archive'), now()+i*interval '1 hour'
 FROM generate_series(1,100) i`)
	if err != nil {
		t.Fatal(err)
	}
	full, err := s.list(ctx, Filter{Query: "archive", PerPage: 100})
	if err != nil || len(full.Cards) != 100 {
		t.Fatalf("full window: %v", err)
	}
	for p := 1; p <= 10; p++ {
		page, err := s.list(ctx, Filter{Query: "archive", PerPage: 10, Page: p})
		if err != nil || len(page.Cards) != 10 {
			t.Fatalf("page %d: %v", p, err)
		}
		for i, card := range page.Cards {
			if card.ID != full.Cards[(p-1)*10+i].ID {
				t.Fatalf("page %d offset %d changed order", p, i)
			}
		}
	}
	if full.Cards[11].Title != "Archive book 10" {
		t.Fatal(full.Cards[11].Title)
	}
}

func TestVersionedDownloadAndEditionLanguage(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []struct{ title, lang string }{
		{"The Search Handbook", "en"}, {"Search Handbook Deluxe", "de"},
		{"Ubuntu 24.04 LTS", ""}, {"The Ubuntu 24.04 Handbook", "en"},
	} {
		_, err := db.Exec(ctx, `WITH pub AS (INSERT INTO resources(title,name_key,status,search_tsv)
   VALUES($1,$1,'published',array_to_tsvector($3::text[])) RETURNING id)
   INSERT INTO resource_languages(resource_id,codes) SELECT id,ARRAY[$2::text] FROM pub WHERE $2<>''`, entry.title, entry.lang, textsearch.DocTokens(entry.title))
		if err != nil {
			t.Fatal(err)
		}
	}
	for q, want := range map[string]string{"Search Handbook": "The Search Handbook", "Ubuntu 24.04": "Ubuntu 24.04 LTS"} {
		l, err := s.list(ctx, Filter{Query: q, Language: "en"})
		if err != nil || len(l.Cards) != 2 || l.Cards[0].Title != want {
			t.Fatalf("%s: %v %+v", q, err, l)
		}
	}
	l, err := s.list(ctx, Filter{Query: "Search Handbook", Language: "en", ResourceLanguage: "de"})
	if err != nil || len(l.Cards) != 1 || l.Cards[0].Title != "Search Handbook Deluxe" {
		t.Fatalf("language filter: %v %+v", err, l)
	}
}

func TestObservedIsNotVerified(t *testing.T) {
	for _, tc := range []struct {
		c    Card
		want string
	}{
		{Card{Origin: "本轮复核", States: []string{"unchecked"}}, "未检查"},
		{Card{Origin: "本轮发现", States: []string{"unsupported"}}, ""},
		{Card{Origin: "本轮发现", Active: 2, Valid: 1, Invalid: 1}, "有效"},
		{Card{Origin: "本轮复核", Active: 2, States: []string{"needs_code", "invalid"}}, "需要提取码"},
	} {
		if got := tc.c.Availability(); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}
