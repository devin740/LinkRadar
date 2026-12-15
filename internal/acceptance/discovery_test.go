package acceptance

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
	"github.com/devin740/LinkRadar/internal/worker"
)

func TestBitmagnetStagingAndLocalSearch(t *testing.T) {
	const hash = "0123456789abcdef0123456789abcdef01234567"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":{"torrentContent":{"search":{"hasNextPage":false,"items":[{"updatedAt":"2026-05-07T10:20:30Z","torrent":{"infoHash":"%s","name":"Example Collection","size":10240,"filesStatus":"multi","filesCount":2,"files":[{"path":"data/sampleone.parquet","size":10000},{"path":"corpusneedle.txt","size":240}]}}]}}}}`, hash)
	}))
	defer srv.Close()
	t.Setenv("LR_BITMAGNET_URL", srv.URL+"/graphql")
	pool := testdb.New(t)
	cfg := testConfig(t)
	ctx := context.Background()
	addSource(t, pool, "dht", "bitmagnet", "", map[string]any{})
	rt := worker.New(pool, cfg)
	if err := rt.Pipeline.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	if err := worker.ScheduleTickForTest(ctx, rt); err != nil {
		t.Fatal(err)
	}
	runPending(t, rt, jobs.LaneBackground)
	if count(t, pool, "SELECT count(*) FROM resources WHERE category='dataset'") != 1 || count(t, pool, "SELECT count(*) FROM staged_items WHERE state='done'") != 1 {
		t.Fatal("DHT metadata was not staged and classified")
	}
	addEngineSource(t, pool, "fake")
	s, err := web.New(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	get := func(path, needle string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), needle) {
			t.Errorf("%s: HTTP %d, missing %s", path, rec.Code, needle)
		}
	}
	for _, q := range []string{hash, "btih:" + hash, "链接 magnet:?xt=urn:btih:" + hash, "magnet:?xt=urn:btih:" + hash + "&tr=https%3A%2F%2Ftracker.example%2F"} {
		get("/search?q="+url.QueryEscape(q), "Example Collection")
	}
	get("/api/v1/resources?q=corpusneedle", "Example Collection")
	if count(t, pool, "SELECT count(*) FROM search_tasks") != 0 || count(t, pool, "SELECT count(*) FROM search_queries") != 0 {
		t.Fatal("exact lookup escaped the local index")
	}
}

func TestExistingFileHintsAndLockedCategory(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	rt := worker.New(pool, testConfig(t))
	_, err := pool.Exec(ctx, `INSERT INTO resources(title,category,manual_locks,origin_source,origin_key,status,meta)
 VALUES('Legacy Example','uncategorized','{}','fixture','1','published','{"extra_key":true}'),
 ('Locked Example','book','{category}','fixture','2','published','{}');
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri)
 SELECT id, 'magnet', 'btih:'||lpad(origin_key,40,'0'), 'magnet:?xt=urn:btih:'||lpad(origin_key,40,'0'),
 'magnet:?xt=urn:btih:'||lpad(origin_key,40,'0')||'&dn=corpus.parquet&xl=1024' FROM resources WHERE origin_source='fixture'`)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := jobs.Enqueue(ctx, pool, jobs.Spec{Kind: "reclassify", Lane: jobs.LaneMaintenance, Payload: map[string]int64{"after_id": 0}}); err != nil {
		t.Fatal(err)
	}
	runPending(t, rt, jobs.LaneMaintenance)
	if count(t, pool, `SELECT count(*) FROM resources WHERE (category='dataset' AND meta ? 'extra_key' OR origin_key='2' AND category='book')
 AND meta->>'size'='1024' AND meta->'files'->0->>'path'='corpus.parquet' AND NOT (meta ? 'files_status')`) != 2 {
		t.Fatal("incorrect file hints, metadata loss or manual override")
	}
	// Duplicate passes do not write new evidence or rebuild an unchanged index.
	var version string
	if err := pool.QueryRow(ctx, `SELECT xmin::text FROM resources WHERE origin_source='fixture' AND origin_key='1'`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE resources SET manual_locks='{}' WHERE origin_source='fixture' AND origin_key='2'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := jobs.Enqueue(ctx, pool, jobs.Spec{Kind: "reclassify", Lane: jobs.LaneMaintenance, Payload: map[string]int64{"after_id": 0}}); err != nil {
		t.Fatal(err)
	}
	runPending(t, rt, jobs.LaneMaintenance)
	var after string
	if err := pool.QueryRow(ctx, `SELECT xmin::text FROM resources WHERE origin_source='fixture' AND origin_key='1'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if version != after || count(t, pool, `SELECT count(*) FROM resources WHERE category='dataset'`) != 2 || count(t, pool, `SELECT count(*) FROM classifications WHERE method='rules'`) != 3 {
		t.Fatal("unchanged rows should stay untouched, and an unlocked category should be reconsidered")
	}

}
