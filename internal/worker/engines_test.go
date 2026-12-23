package worker

import (
	"context"
	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/metrics"
	"github.com/devin740/LinkRadar/internal/seed"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
	"testing"
)

func TestIndependentEngineLeases(t *testing.T) {
	ctx := t.Context()
	rt := New(testdb.New(t), &config.Config{WorkersBackground: 3})
	if _, err := seed.Sources(ctx, rt.Pool); err != nil {
		t.Fatal(err)
	}
	if err := rt.scheduleTick(ctx); err != nil {
		t.Fatal(err)
	}
	ch := make(chan error, 3)
	for _, k := range []string{"github", "webcrawl", "directory"} {
		go func() {
			j, e := rt.Queue.ClaimBackground(ctx, k)
			if e == nil && (j == nil || j.DedupeKey == nil || *j.DedupeKey != "discover:"+k+":incremental") {
				t.Errorf("claim %s: %v", k, j)
			}
			ch <- e
		}()
	}
	for range 3 {
		if err := <-ch; err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range []string{"github", "webcrawl", "directory"} {
		src, err := rt.LoadSource(ctx, k)
		if err != nil {
			t.Fatal(err)
		}
		a, err := rt.BuildAdapter(src, 0)
		if err != nil {
			t.Fatal(err)
		}
		switch v := a.(type) {
		case *crawler.Directory:
			if k != "directory" || v.Ingest != nil {
				t.Fatal("directory cannot ingest")
			}
		case *crawler.Crawler:
			if k != "webcrawl" || v.Ingest == nil {
				t.Fatal("resource adapter")
			}
		case *githubAdapter:
			if k != "github" {
				t.Fatal("code adapter")
			}
		default:
			t.Fatal(k)
		}
		if _, err := rt.Pool.Exec(ctx, "UPDATE sources SET enabled=(id<>$1) WHERE id IN ('github','webcrawl','directory')", k); err != nil {
			t.Fatal(err)
		}
		out, err := rt.handleDiscover(ctx, &jobs.Job{Payload: []byte(`{"source_id":"` + k + `","mode":"incremental"}`)})
		if err != nil || out.State != "succeeded" {
			t.Fatalf("disable %s: %v", k, err)
		}
		var count int
		if err := rt.Pool.QueryRow(ctx, "SELECT count(*) FROM sources WHERE enabled").Scan(&count); err != nil || count != 2 {
			t.Fatal(count, err)
		}
	}
	rt.diskPaused.Store(true)
	for _, k := range []string{"directory", "webcrawl", "github"} {
		if !rt.blocked(k) {
			t.Fatal(k)
		}
	}
}

func TestGitHubRunCounts(t *testing.T) {
	ctx := context.Background()
	rt := New(testdb.New(t), &config.Config{})
	if _, err := seed.Sources(ctx, rt.Pool); err != nil {
		t.Fatal(err)
	}
	src, err := rt.LoadSource(ctx, "github")
	if err != nil {
		t.Fatal(err)
	}
	a := githubAdapter{rt: rt}
	for i := 0; i < 2; i++ {
		saved, created, err := a.store(ctx, []ghRepo{{ID: 42, FullName: "unit/tiny", Stars: i}})
		if err != nil || created != 1-i || saved != 1 {
			t.Fatal(saved, created, err)
		}
		var id int64
		if err = rt.Pool.QueryRow(ctx, `INSERT INTO crawl_runs(source_id,mode) VALUES('github','incremental') RETURNING id`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		rt.finishRun(ctx, id, src, "incremental", &sources.Result{Stats: sources.Stats{NewItems: created, Candidates: saved}}, nil)
		var ok bool
		if err = rt.Pool.QueryRow(ctx, `SELECT stats->>'created'=stats->>'new_items' AND (stats->>'updated')::int=$2 FROM crawl_runs WHERE id=$1`, id, i).Scan(&ok); err != nil || !ok {
			t.Fatal("run totals", err)
		}
	}
	o, err := metrics.New(rt.Pool).Overview(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if o.Engines.Code.Total != 1 || o.Engines.Resources.Total != 0 || o.Engines.Code.Sources != 1 || o.Engines.Sites.Sources != 1 || o.Engines.SeedDomains < 300 {
		t.Fatal(o.Engines)
	}
	t.Logf("%+v", o.Engines)
}
