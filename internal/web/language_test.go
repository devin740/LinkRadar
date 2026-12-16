package web

import (
	"fmt"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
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
