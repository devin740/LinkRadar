package dht_test

import (
	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/dht"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/seed"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
	"github.com/devin740/LinkRadar/internal/worker"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNativeWorkerDiscovery(t *testing.T) {
	t.Setenv("LR_NATIVE_DHT", "true")
	t.Setenv("LR_PRIVATE_MODE", "false") // This fixture also exercises the optional guest search API.
	t.Setenv("DATABASE_URL", "unused")
	ctx := t.Context()
	pool := testdb.New(t)
	cfg, e := config.Load()
	if e != nil {
		t.Fatal(e)
	}
	cfg.AutoPublish = true
	cfg.WorkersBackground = 1
	if _, e = seed.Sources(ctx, pool); e != nil {
		t.Fatal(e)
	}
	if _, e = pool.Exec(ctx, `UPDATE sources SET enabled=(id='native-dht'),item_budget=2,page_budget=4`); e != nil {
		t.Fatal(e)
	}
	rt := worker.New(pool, cfg)
	rt.Native = &sources.NativeDHT{Network: dht.WorkerNetwork(t)}
	if e = rt.Pipeline.ReloadRules(ctx); e != nil {
		t.Fatal(e)
	}
	if e = worker.ScheduleTickForTest(ctx, rt); e != nil {
		t.Fatal(e)
	}
	for _, lane := range []string{jobs.LaneDHT, jobs.LaneBackground} {
		for range 10 {
			j, e := rt.Queue.Claim(ctx, lane)
			if e != nil {
				t.Fatal(e)
			}
			if j == nil {
				break
			}
			worker.RunJobForTest(ctx, rt, j)
		}
	}
	var stats string
	if e = pool.QueryRow(ctx, `select stats::text from crawl_runs where source_id='native-dht'`).Scan(&stats); e != nil {
		t.Fatal(e)
	}
	t.Log(stats)
	if !strings.Contains(stats, `"Verified": 1`) || !strings.Contains(stats, `"created": 1`) {
		t.Fatal("missing end-to-end telemetry")
	}
	var n int
	if e = pool.QueryRow(ctx, `select count(*) from resources where status='published' and category<>'' and search_tsv @@ 'astrometrics'::tsquery`).Scan(&n); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	var cooling, compact bool
	if e = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dht_sampler_cooldowns WHERE expires_at>extract(epoch FROM now())), NOT(cursor ? 'cooldown') FROM source_cursors WHERE source_id='native-dht' AND lane='incremental'`).Scan(&cooling, &compact); e != nil || !cooling || !compact {
		t.Fatal(cooling, compact, e)
	}
	srv, e := web.New(pool, cfg)
	if e != nil {
		t.Fatal(e)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/resources?q=astrometrics", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Open Dataset") {
		t.Fatal(rec.Code, rec.Body.String())
	}
}
