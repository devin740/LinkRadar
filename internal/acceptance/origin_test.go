package acceptance

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
	"github.com/devin740/LinkRadar/internal/worker"
)

// Opt-in end-to-end smoke test. The only route is a public publisher's
// directory. No keyword is appended and no resource is downloaded.
func TestLivePublisherOrigin(t *testing.T) {
	if os.Getenv("LR_TEST_ORIGIN") != "true" {
		t.Skip("requires public HTTPS")
	}
	pool := testdb.New(t)
	cfg := testConfig(t)
	cfg.AllowPrivateFetch = false
	cfg.SearchTaskBudget = 30 * time.Second
	s, err := web.New(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{pool: pool, h: s.Handler(), rt: worker.New(pool, cfg)}
	ctx := t.Context()
	if err = f.rt.Pipeline.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO sources (id,kind,name,enabled) VALUES
	('webcrawl','webcrawl','crawler',true),('search-origin','search','origin',true),
	('search-hashcards','search','external disabled by policy',true)`)
	if err != nil {
		t.Fatal(err)
	}
	cr := crawler.Crawler{Pool: pool, Fetch: f.rt.Fetch, Cfg: crawler.Config{NoBuiltinSeeds: true, NoRender: true, Seeds: []string{"https://releases.ubuntu.com/24.04/"}, IdleSeconds: 1, RunMinutes: 1}}
	res, err := cr.Discover(ctx, &sources.Env{Fetch: f.rt.Fetch, Source: sources.Source{ID: "webcrawl", PageBudget: 1, MaxConcurrency: 1, RequestIntervalMS: 2000, TimeoutSeconds: 20}}, "incremental", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("discovery %+v", res.Stats)
	if count(t, pool, `SELECT count(*) FROM crawl_frontier WHERE origin_terms @@ 'ubuntu'::tsquery AND state='done'`) != 1 || count(t, pool, `SELECT count(*) FROM resources`) != 0 {
		t.Fatal("expected a crawled route with no preloaded results")
	}
	w := f.send("POST", "/api/search/online", "q=ubuntu&request_id=lr-public-test", "a", false)
	var task struct {
		ID string `json:"task_id"`
	}
	if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &task) != nil || task.ID == "" {
		t.Fatal(w.Code, w.Body.String())
	}
	runPending(t, f.rt, jobs.LaneInteractive)
	var state, progress string
	var requests, found int
	err = pool.QueryRow(ctx, `SELECT status,progress::text,requests,found FROM search_tasks WHERE id=$1 AND intent->'sources'='["origin"]'`, task.ID).Scan(&state, &progress, &requests, &found)
	t.Log(state, requests, found, progress)
	if err != nil || found == 0 || requests == 0 || count(t, pool, `SELECT count(*) FROM search_evidence WHERE engine='origin'`) == 0 {
		t.Fatal("no live publisher evidence", err)
	}
}

func TestOriginEmptyIndexDoesNotBorrowHistory(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.rt.Engines = nil
	if _, err := f.pool.Exec(ctx, `UPDATE sources SET config='{}' WHERE id='netsearch';
	INSERT INTO sources(id,kind,name,enabled,config) VALUES('webcrawl','webcrawl','web',true,'{}'),('search-origin','search','origin',true,'{"profile":"origin"}')`); err != nil {
		t.Fatal(err)
	}
	id := f.submit(t, "origin-empty")
	runPending(t, f.rt, jobs.LaneInteractive)
	var scope, state string
	var requests, found int
	if err := f.pool.QueryRow(ctx, `SELECT scope,status,requests,found FROM search_tasks WHERE id=$1 AND intent->'sources'='["origin"]'`, id).Scan(&scope, &state, &requests, &found); err != nil || scope != "online" || state != "completed" || requests != 0 || found != 0 {
		t.Fatal(scope, state, requests, found, err)
	}
	if count(t, f.pool, "SELECT count(*) FROM resources") == 0 || count(t, f.pool, "SELECT count(*) FROM search_evidence") != 0 {
		t.Fatal("expected history but no new evidence")
	}
	w := f.send("GET", "/api/search/tasks/"+id, "", "a", false)
	var view struct {
		Note string `json:"message"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil || view.Note != "本机索引尚无匹配的公开页面，本轮未发出请求。" {
		t.Fatal(w.Code, w.Body.String())
	}
}
