package web

import (
	"fmt"
	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/testdb"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

// All labels are synthetic expectations, not human-reviewed ground truth.
func TestSyntheticQuality(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	s, err := New(pool, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	pipe := ingest.New(pool, ingest.Options{AutoPublish: true})
	if e := pipe.ReloadRules(ctx); e != nil {
		t.Fatal(e)
	}
	read := func(name string) [][]string {
		data, e := os.ReadFile("testdata/" + name + ".tsv")
		if e != nil {
			t.Fatal(e)
		}
		var out [][]string
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			out = append(out, strings.Split(line, "\t"))
		}
		return out
	}
	add := func(title string, n int, key string) int64 {
		r, e := pipe.Ingest(ctx, ingest.Candidate{SourceID: "sample", ItemKey: key, Title: title, Links: []ingest.CandidateLink{{URI: fmt.Sprintf("https://pan.quark.cn/s/quality%07d", n)}}})
		if e != nil || r.ResourceID == 0 {
			t.Fatal(r, e)
		}
		return r.ResourceID
	}
	correct, unknown, hits, duplicates, falseMerge, missed := 0, 0, 0, 0, 0, 0
	confusion := map[string]int{}
	var high, exact, compatible int
	for i, row := range read("labels") {
		add(row[1], i, fmt.Sprint(i))
		result := pipe.Engine().Classify(classify.Input{Title: row[1]})
		cat := result.Category
		// Keep the original exact-label metric. Report separately where
		// a coarse expectation was refined to an allowed subcategory.
		if result.Confidence >= 0.9 && cat != "uncategorized" {
			high++
			if cat == row[0] {
				exact++
			}
			if cat == row[0] || pipe.Engine().Parent(cat) == row[0] {
				compatible++
			}
		}
		if cat == row[0] {
			correct++
		} else {
			t.Log(row[1], row[0], cat)
		}
		if cat == "uncategorized" {
			unknown++
		}
		confusion[row[0]+"/"+cat]++
	}
	ranks := []int{}
	for _, row := range read("queries") {
		l, e := s.list(ctx, Filter{Query: row[0], PerPage: 10, Public: true})
		if e != nil {
			t.Fatal(e)
		}
		seen := map[int64]bool{}
		rank := 0
		for i, c := range l.Cards {
			if seen[c.ID] {
				duplicates++
			}
			seen[c.ID] = true
			if c.Title == row[1] && rank == 0 {
				hits++
				rank = i + 1
			}
		}
		ranks = append(ranks, rank)
	}
	for i, row := range read("pairs") {
		n := 100 + i*2
		a := add(row[1], n, fmt.Sprint(n))
		same := row[0] == "true"
		m := n
		if !same {
			m++
		}
		b := add(row[2], m, fmt.Sprint(n+1))
		if a == b && !same {
			falseMerge++
		}
		if a != b && same {
			missed++
		}
	}
	t.Logf("score >=0.90 exact=%d/%d same or more specific=%d/%d", exact, high, compatible, high)
	t.Logf("correct %d/60 unknown %d confusion %v hit %d/30 ranks %v duplicate IDs %d false merge %d missed %d", correct, unknown, confusion, hits, ranks, duplicates, falseMerge, missed)
	if falseMerge+missed+duplicates != 0 || hits == 0 {
		t.Fail()
	}
}

func TestScale(t *testing.T) {
	if os.Getenv("LR_SCALE") == "" {
		t.Skip("set LR_SCALE for 100k benchmark")
	}
	ctx := t.Context()
	pool := testdb.New(t)
	s, err := New(pool, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{10000, 100000} {
		_, err := pool.Exec(ctx, `INSERT INTO resources(title,search_tsv,status) SELECT 'wide '||i,to_tsvector('simple','wide '||CASE WHEN i%1000=0 THEN 'narrow' ELSE 'word' END),'published' FROM generate_series((select count(*)::int+1 from resources),$1::int) i`, n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, "ANALYZE resources"); err != nil {
			t.Fatal(err)
		}
		rows, e := pool.Query(ctx, `EXPLAIN ANALYZE SELECT id FROM resources WHERE search_tsv @@ 'narrow'::tsquery AND status='published' LIMIT 10`)
		if e != nil {
			t.Fatal(e)
		}
		for rows.Next() {
			var line string
			if e := rows.Scan(&line); e != nil {
				t.Fatal(e)
			}
			t.Log(line)
		}
		rows.Close()
		for _, f := range []Filter{{Query: "wide"}, {Query: "narrow"}, {Query: "wide", Sort: "updated"}, {Query: "wide", Page: 60}, {Query: "wide", Provider: "quark", Check: "valid"}} {
			var ms []int64
			for range 10 {
				start := time.Now()
				l, e := s.list(ctx, f)
				if e != nil {
					t.Fatal(e)
				}
				if f.Provider == "" && l.Total == 0 {
					t.Fatal("no matches")
				}
				ms = append(ms, time.Since(start).Microseconds())
			}
			cold := ms[0]
			sort.Slice(ms, func(i, j int) bool { return ms[i] < ms[j] })
			t.Log(n, f.Query, f.Sort, f.Page, f.Provider, "first/p50/p95 us", cold, ms[4], ms[9])
		}
	}
}

// A separate, leaf-labelled audit. Keep the legacy coarse labels and their
// exact score intact. Guard coverage so abstention cannot inflate precision.
func TestLeafAudit(t *testing.T) {
	pipe := ingest.New(testdb.New(t), ingest.Options{})
	if err := pipe.ReloadRules(t.Context()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("testdata/leaf-audit.tsv")
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(data)), "\n")
	high, match, correct, unknown := 0, 0, 0, 0
	for _, row := range rows {
		want, title, ok := strings.Cut(row, "\t")
		if !ok || title == "" {
			t.Fatal("malformed label")
		}
		r := pipe.Engine().Classify(classify.Input{Title: title})
		if r.Category == "uncategorized" {
			unknown++
		}
		if r.Category == want {
			correct++
		} else {
			t.Logf("%q expected %s got %s (%.2f)", title, want, r.Category, r.Confidence)
		}
		if r.Confidence >= .9 && r.Category != "uncategorized" {
			high++
			if r.Category == want {
				match++
			}
		}
	}
	t.Logf("leaf exact=%d/%d high-confidence exact=%d/%d unknown=%d", correct, len(rows), match, high, unknown)
	if len(rows) != 60 || high < 45 || 10*match < 9*high || correct < 54 {
		t.Fail()
	}
}

func TestCatalogHints(t *testing.T) {
	pipe := ingest.New(testdb.New(t), ingest.Options{})
	if err := pipe.ReloadRules(t.Context()); err != nil {
		t.Fatal(err)
	}
	for hint, want := range map[string]string{
		"Paper": "paper", "Repository > 论文": "paper",
		"Live Action - Raw": "video", "Live Action - English-translated": "video",
		"Anime - Raw": "anime", "Anime - English-translated": "anime",
		"Literature - Raw": "book", "Literature - English-translated": "book",
		"Audio - Lossless": "lossless", "Audio - Lossy": "music",
		"Paper Craft": "uncategorized",
	} {
		if r := pipe.Engine().Classify(classify.Input{Title: "Amber Tide", SourceHints: []string{hint}}); r.Category != want {
			t.Errorf("hint %q: want %s got %s (%v)", hint, want, r.Category, r.Scores)
		}
	}
}
