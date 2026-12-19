package web

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

type evalCase struct{ ID, Language, Feature, Query, Preferred, Distractor string }

func TestSearchPairs(t *testing.T) {
	path := os.Getenv("LR_CASES")
	if path == "" {
		path = "../../testdata/global-cases.jsonl"
	}
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	var cases []evalCase
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		var c evalCase
		if json.Unmarshal(scan.Bytes(), &c) != nil || c.Query == "" || c.Preferred == "" || c.Preferred == c.Distractor || len(c.Query) > 1024 || len(cases) >= 1000 {
			t.Fatal("invalid case", len(cases)+1)
		}
		cases = append(cases, c)
	}
	if len(cases) == 0 || scan.Err() != nil {
		t.Fatal("empty or invalid cases")
	}
	ctx := t.Context()
	pool := testdb.New(t)
	s, e := New(pool, &config.Config{AutoPublish: true})
	if e != nil {
		t.Fatal(e)
	}
	passed := 0
	for _, c := range cases {
		var ranks []string
		ok := true
		for _, seed := range []int64{11, 29, 52} {
			if _, e := pool.Exec(ctx, "DELETE FROM resources"); e != nil {
				t.Fatal(e)
			}
			for _, i := range rand.New(rand.NewSource(seed)).Perm(2) {
				title := []string{c.Preferred, c.Distractor}[i]
				if _, e := pool.Exec(ctx, `INSERT INTO resources(title,status,search_tsv,first_seen_at,updated_at,content_updated_at) VALUES($1,'published',array_to_tsvector($2::text[]),'2025-01-01','2025-01-01','2025-01-01')`, title, textsearch.DocTokens(title)); e != nil {
					t.Fatal(e)
				}
			}
			l, e := s.list(ctx, Filter{Public: true, Query: c.Query, Language: c.Language})
			if e != nil {
				t.Fatal(c.ID, e)
			}
			a, b := 0, 0
			for i, item := range l.Cards {
				if item.Title == c.Preferred {
					a = i + 1
				}
				if item.Title == c.Distractor {
					b = i + 1
				}
			}
			ranks = append(ranks, fmt.Sprintf("%d/%d", a, b))
			if a == 0 || b > 0 && b <= a {
				ok = false
			}
		}
		if ok {
			passed++
		}
		t.Logf("PAIR %q %q %t %s", c.ID, c.Language, ok, strings.Join(ranks, ","))
	}
	t.Logf("PAIRS %d/%d", passed, len(cases))
	if os.Getenv("LR_CASES") == "" && passed != len(cases) {
		t.Errorf("ranking regression on %d built-in cases", len(cases)-passed)
	}
}
func TestGlobalScale(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("LR_SCALE_ROWS"))
	if n < 10000 || n > 1000000 {
		t.Skip("LR_SCALE_ROWS=100000 or 1000000")
	}
	pool := testdb.New(t)
	ctx := t.Context()
	s, e := New(pool, &config.Config{AutoPublish: true})
	if e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	_, e = pool.Exec(ctx, `INSERT INTO resources(title,status,search_tsv) SELECT title,'published',to_tsvector('simple',title) FROM (select 'edition '||(i%1000)||' open archive '||i AS title FROM generate_series(1,$1::int) i) a`, n)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("rows %d rate %.1f/s", n, float64(n)/time.Since(start).Seconds())
	if _, e = pool.Exec(ctx, "ANALYZE resources"); e != nil {
		t.Fatal(e)
	}
	var size, indices int64
	if e = pool.QueryRow(ctx, `SELECT pg_total_relation_size('resources'),pg_indexes_size('resources')`).Scan(&size, &indices); e != nil {
		t.Fatal(e)
	}
	t.Log("bytes", size, "indexes", indices)
	for _, query := range []string{"edition 872 open", "open archive"} {
		var samples []int64
		for range 40 {
			start = time.Now()
			l, e := s.list(ctx, Filter{Query: query, Public: true, PerPage: 24})
			if e != nil || l.Total == 0 {
				t.Fatal(query, e)
			}
			samples = append(samples, time.Since(start).Microseconds())
		}
		cold := samples[0]
		samples = samples[1:]
		sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		t.Log(query, "first,p50,p95,p99_us", cold, samples[19], samples[37], samples[38], "heap_bytes", mem.HeapAlloc)
		rows, e := pool.Query(ctx, `EXPLAIN (ANALYZE,BUFFERS) SELECT id FROM resources WHERE status='published' AND search_tsv @@ $1::tsquery LIMIT 160`, textsearch.ParseQuery(query).TSQuery())
		if e != nil {
			t.Fatal(e)
		}
		for rows.Next() {
			var line string
			if e = rows.Scan(&line); e != nil {
				t.Fatal(e)
			}
			t.Log(line)
		}
		rows.Close()
	}
}
