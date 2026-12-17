package web

import (
	"fmt"
	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"math"
	"sort"
	"testing"
)

// Fixed secondary corpus. Grade 3 primary work, 2 relevant alternative,
// 1 related item, 0 irrelevant. A work gets credit at its first rank only.
func TestGradedRetrieval(t *testing.T) {
	type doc struct {
		title, key  string
		grade       int
		extra, dead bool
	}
	type query struct {
		lang, kind, q string
		docs          []doc
	}
	cases := []query{
		{"en", "software", "Orion 3.4", []doc{{"Orion 3.40", "bad", 0, false, false}, {"Orion 3.4 Linux", "linux", 3, false, false}, {"Orion 3.4 Linux mirror", "linux", 3, true, false}, {"Orion 3.4 docs", "doc", 1, false, false}, {"Orion 3.4 macOS", "mac", 2, true, false}}},
		{"zh", "dataset", "机器学习", []doc{{"Machine learning handbook", "guide", 2, false, false}, {"机器学习 概论", "intro", 3, true, false}, {"机器学习 广告", "ad", 0, false, false}}},
		{"fr", "book", "ecologie", []doc{{"Écologie marine", "ocean", 3, false, false}, {"Écologie forestière", "forest", 2, true, false}, {"Biologie", "bio", 0, false, false}}},
		{"ja", "book", "夏目漱石", []doc{{"Natsume Soseki stories", "stories", 3, false, false}, {"漱石論", "critical", 0, false, false}, {"なつめそうせき 入門", "intro", 1, true, false}}},
		{"ru", "code", "Линукс kernel", []doc{{"Linux kernel reference", "ref", 3, false, false}, {"Линукс kernel SDK", "sdk", 2, true, false}, {"Linux shell", "wrong", 0, true, false}}},
		{"en", "software", "Nebula arm64", []doc{{"Nebula amd64", "x86", 0, false, false}, {"Nebula aarch64", "arm", 3, true, false}, {"Nebula arm64 nightly", "test", 0, false, true}}},
		{"en", "book", "Modern C#", []doc{{"Modern C", "bad", 0, false, false}, {"Modern C# guide", "guide", 3, false, false}, {"Modern C# guide reprint", "guide", 3, true, false}}},
		{"es", "dataset", "archivos regionales", []doc{{"Archivos regionales año 2023", "data23", 3, false, true}, {"Archivos regionales 2024", "data24", 3, true, false}}},
		{"en", "none", "emptyatlas", []doc{{"unrelated dataset", "x", 0, false, false}}},
	}
	pool := testdb.New(t)
	ctx := t.Context()
	s, e := New(pool, &config.Config{AutoPublish: true})
	if e != nil {
		t.Fatal(e)
	}
	for _, expanded := range []bool{false, true} {
		var recall, ndcg, mrr float64
		var empty, duplicates, top, n int
		for _, c := range cases {
			if _, e = pool.Exec(ctx, `TRUNCATE resources CASCADE`); e != nil {
				t.Fatal(e)
			}
			grades := map[string]int{}
			docs := map[int64]doc{}
			for i, d := range c.docs {
				if !expanded && d.extra {
					continue
				}
				var id int64
				if e = pool.QueryRow(ctx, `INSERT INTO resources(title,status,search_tsv,first_seen_at,content_updated_at) VALUES($1,'published',array_to_tsvector($2::text[]),'2025-01-01','2025-01-01') returning id`, d.title, textsearch.DocTokens(d.title)).Scan(&id); e != nil {
					t.Fatal(e)
				}
				state := "valid"
				if d.dead {
					state = "invalid"
				} else if d.grade > 0 {
					grades[d.key] = d.grade
				}
				if _, e = pool.Exec(ctx, `insert into resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)values($1,'direct',$2,$2,$2,$3)`, id, fmt.Sprintf("https://docs.example/%d.pdf", i), state); e != nil {
					t.Fatal(e)
				}
				docs[id] = d
			}
			l, e := s.list(ctx, Filter{Public: true, Query: c.q, Language: c.lang, PerPage: 20})
			if e != nil {
				t.Fatal(e)
			}
			if len(l.Cards) == 0 {
				empty++
			}
			seen := map[string]bool{}
			hits, first, dcg := 0, 0, 0.0
			gain := func(v, r int) float64 { return (math.Exp2(float64(v)) - 1) / math.Log2(float64(r+2)) }
			for i, item := range l.Cards {
				d := docs[item.ID]
				if d.dead {
					t.Fatal("expired-only result")
				}
				if i < 10 {
					top++
					if seen[d.key] {
						duplicates++
					}
				}
				if seen[d.key] {
					continue
				}
				seen[d.key] = true
				if d.grade > 0 {
					hits++
					if i < 10 {
						if first == 0 {
							first = i + 1
						}
						dcg += gain(d.grade, i)
					}
				}
			}
			var ideal []int
			for _, g := range grades {
				ideal = append(ideal, g)
			}
			sort.Sort(sort.Reverse(sort.IntSlice(ideal)))
			idcg := 0.0
			for i, g := range ideal {
				idcg += gain(g, i)
			}
			t.Logf("GROUP %t %s %s hits=%d relevant=%d rank=%d", expanded, c.lang, c.kind, hits, len(grades), first)
			if len(ideal) > 0 {
				n++
				recall += float64(hits) / float64(len(ideal))
				ndcg += dcg / idcg
				if first > 0 {
					mrr += 1 / float64(first)
				}
			}
		}
		t.Logf("GRADED expanded=%t answerable=%d recall20=%.4f ndcg10=%.4f mrr10=%.4f zero=%d/%d duplicate=%d/%d", expanded, n, recall/float64(n), ndcg/float64(n), mrr/float64(n), empty, len(cases), duplicates, top)
	}
}
