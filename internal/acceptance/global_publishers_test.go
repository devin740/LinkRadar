package acceptance

import (
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/metadata"
	"github.com/devin740/LinkRadar/internal/seed"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/devin740/LinkRadar/internal/worker"
	"os"
	"strings"
	"testing"
)

// Explicit acceptance only. The operator selects compiled publisher IDs.
// No user query or input URL leaves the test process.
func TestPublisherIngestion(t *testing.T) {
	ids := strings.Fields(os.Getenv("LR_TEST_PUBLISHERS"))
	if len(ids) == 0 {
		t.Skip("set LR_TEST_PUBLISHERS to reviewed IDs")
	}
	ctx := t.Context()
	pool := testdb.New(t)
	cfg := testConfig(t)
	cfg.AllowPrivateFetch = false
	if _, e := seed.Sources(ctx, pool); e != nil {
		t.Fatal(e)
	}
	var enabled []string
	for _, id := range ids {
		if _, e := metadata.Find("meta-" + id); e != nil {
			t.Fatal(e)
		}
		enabled = append(enabled, "meta-"+id)
	}
	if _, e := pool.Exec(ctx, `UPDATE sources SET enabled=(id=any($1)),timeout_seconds=30,max_retries=0,item_budget=50`, enabled); e != nil {
		t.Fatal(e)
	}
	cfg.UserAgent = "devin740/LinkRadar/1.1.0 (https://github.com/devin740/LinkRadar)"
	rt := worker.New(pool, cfg)
	if e := rt.Pipeline.ReloadRules(ctx); e != nil {
		t.Fatal(e)
	}
	if e := worker.ScheduleTickForTest(ctx, rt); e != nil {
		t.Fatal(e)
	}
	runPending(t, rt, jobs.LaneBackground)
	rows, e := pool.Query(ctx, `select s.id,s.status,split_part(coalesce(s.last_error,''),' (',1),count(d.doc_key),coalesce(array_agg(d.title order by d.doc_key) filter(where d.title is not null and not d.adult),'{}') from sources s left join metadata_documents d on d.source_id=s.id where s.enabled group by s.id order by s.id`)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var id, status, reason string
		var docs, hits int
		var titles []string
		if e = rows.Scan(&id, &status, &reason, &docs, &titles); e != nil {
			t.Fatal(e)
		}
		for _, title := range titles {
			query := textsearch.ParseQuery(title)
			if query.Empty() {
				continue
			}
			var match bool
			if e = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM metadata_documents WHERE source_id=$1 AND title=$2 AND search_tsv @@ $3::tsquery AND NOT adult)`, id, title, query.TSQuery()).Scan(&match); e != nil {
				t.Fatal(e)
			}
			if match {
				hits++
			}
		}
		if id == "meta-academic" || id == "meta-hashquery" {
			var names []string
			if e = pool.QueryRow(ctx, `select count(*),coalesce(array_agg(title),'{}') from (
             select distinct x.id,x.title from resources x join resource_links l on l.resource_id=x.id
             join link_occurrences o on o.link_id=l.id where o.source_id=$1 and x.status='published'
             and x.category<>'adult' and l.provider='magnet' and l.status='active' and l.check_state<>'invalid'
            ) live`, id).Scan(&docs, &names); e != nil {
				t.Fatal(e)
			}
			for _, title := range names {
				query := textsearch.ParseQuery(title)
				if query.Empty() {
					continue
				}
				var found bool
				if e = pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM resources WHERE title=$1 AND status='published' AND category<>'adult' AND search_tsv @@ $2::tsquery)`, title, query.TSQuery()).Scan(&found); e != nil {
					t.Fatal(e)
				}
				if found {
					hits++
				}
			}
		}
		if len(reason) > 72 {
			reason = reason[:72]
		}
		t.Logf("SOURCE %s %s %d %d %s", id, status, docs, hits, reason)
		n += hits
	}
	if rows.Err() != nil || n == 0 {
		t.Fatal("no confirmed reference hits", rows.Err())
	}
}
