package worker

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"syscall"
	"testing"
	"time"
)

func TestAtomicStage(t *testing.T) {
	db := testdb.New(t)
	cfg := db.Config()
	cfg.MaxConns = 1
	cfg.MinConns = 0
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	rt := New(pool, &config.Config{AutoPublish: true})
	if err := rt.Pipeline.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, a ...any) {
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatal(err)
		}
	}
	c := ingest.Candidate{SourceID: "fixture", ItemKey: "one", Title: "Fixture", Links: []ingest.CandidateLink{{URI: "https://pan.quark.cn/s/abcabcabc123"}}}
	payload, _ := json.Marshal(c)
	exec(`INSERT INTO staged_items(source_id,item_key,payload,created_at) VALUES('fixture','one',$1,now()-interval '7 days'),('bad','two','{}',now()-interval '7 days')`, payload)
	exec(`CREATE FUNCTION inject_stage() returns trigger language plpgsql as $$ BEGIN IF NEW.state='done' THEN RAISE EXCEPTION 'injected'; END IF; RETURN NEW; END $$;
 CREATE TRIGGER inject BEFORE UPDATE ON staged_items FOR EACH ROW EXECUTE FUNCTION inject_stage()`)
	if _, err := rt.handleIngestStaged(ctx, nil); err != nil {
		t.Fatal(err)
	}
	check := func(sql string, n int) {
		var got int
		if err := db.QueryRow(ctx, sql).Scan(&got); err != nil || got != n {
			t.Fatalf("%s got %d want %d err %v", sql, got, n, err)
		}
	}
	check("select count(*) from resources", 0)
	check("select sum(attempts) from staged_items", 2)
	exec("DROP TRIGGER inject ON staged_items;UPDATE staged_items SET next_attempt_at=now() WHERE item_key='one'")
	for range 2 {
		if _, err := rt.handleIngestStaged(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	check("select count(*) from resources", 1)
	check("select count(*) from link_occurrences", 1)
	check("select count(*) from staged_items where state='done'", 1)
}
func TestLeaseFence(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	q := jobs.Queue{Pool: db, Owner: "same", Lease: time.Minute}
	id, _, err := jobs.Enqueue(ctx, db, jobs.Spec{Kind: "online_search", Lane: jobs.LaneInteractive})
	if err != nil {
		t.Fatal(err)
	}
	j, _ := q.Claim(ctx, jobs.LaneInteractive)
	if _, err = db.Exec(ctx, `update jobs set lease_until=now()-interval '1 second' where id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err = q.Fail(ctx, j, syscall.EIO, false, 0); err == nil {
		t.Fatal("expired lease mutated job")
	}
}
func TestExitSignals(t *testing.T) {
	now := time.Unix(100, 0)
	var s signals
	if s.observe(now, "a.example.org", syscall.EHOSTUNREACH, false) == "offline" || s.observe(now, "b.example.org", syscall.EHOSTUNREACH, false) == "offline" || s.observe(now, "y.test", syscall.ENETUNREACH, true) == "offline" {
		t.Fatal("false offline")
	}
	if s.observe(now.Add(3*time.Second), "x.test", syscall.EHOSTUNREACH, false) != "offline" || s.observe(now.Add(4*time.Second), "x.test", nil, false) != "online" {
		t.Fatal("wrong state")
	}
}

func TestRecoverySequence(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	rt := New(db, &config.Config{})
	if err := rt.reportExit(ctx, 2, rt.route(), "offline"); err != nil {
		t.Fatal(err)
	}
	if err := rt.reportExit(ctx, 1, rt.route(), "online"); err != nil {
		t.Fatal(err)
	}
	var state string
	if e := db.QueryRow(ctx, "select state from search_exits").Scan(&state); e != nil || state != "offline" {
		t.Fatal(state, e)
	}
	if err := rt.reportExit(ctx, 3, rt.route(), "online"); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string) {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`insert into resources(title,manual_locks) select 'Synthetic '||i||'.mp3',case when i=9 then '{category}' else '{}' end::text[] from generate_series(1,1001) i;
 update resources set status='merged',merged_into=1 where id=1001;
 CREATE FUNCTION inject_class() returns trigger language plpgsql as $$ BEGIN IF NEW.resource_id=526 THEN RAISE EXCEPTION 'injected'; END IF; RETURN NEW; END $$;
 CREATE TRIGGER inject BEFORE INSERT ON classifications FOR EACH ROW EXECUTE FUNCTION inject_class()`)
	if e := rt.Pipeline.ReloadRules(ctx); e != nil {
		t.Fatal(e)
	}
	rt.reclassifyOnRuleChange(ctx)
	v := rt.Pipeline.Engine().Version()
	pass := func(after int, target string) error {
		payload, _ := json.Marshal(map[string]any{"after_id": after, "target": target})
		_, e := rt.handleReclassify(ctx, &jobs.Job{Payload: payload})
		return e
	}
	for offset := 0; offset < 500; offset += reclassifyBatch {
		if err := pass(offset, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := pass(500, v); err == nil {
		t.Fatal("expected failure")
	}
	var cursor int
	if e := db.QueryRow(ctx, "select cursor_id from classifier_progress where failures=1 and completed_at is null").Scan(&cursor); e != nil || cursor != 500 {
		t.Fatal(cursor, e)
	}
	exec("drop trigger inject on classifications")
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- pass(500, v) }()
	}
	for range 2 {
		if e := <-errs; e != nil {
			t.Fatal(e)
		}
	}
	for offset := 500 + reclassifyBatch; offset <= 1000; offset += reclassifyBatch {
		if err := pass(offset, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := pass(0, "stale"); err != nil {
		t.Fatal(err)
	}
	if _, e := rt.handleReclassify(ctx, &jobs.Job{Payload: []byte(`{"ids":[9]}`)}); e != nil {
		t.Fatal(e)
	}
	if e := db.QueryRow(ctx, "select cursor_id from classifier_progress where processed=1000 and locked=1 and completed_at is not null and (select count(*) from classifications)=1000").Scan(&cursor); e != nil || cursor != 1001 {
		t.Fatal(cursor, e)
	}
}

type fixedCheck struct{}

func (fixedCheck) Do(ctx context.Context, url string, opts fetch.Options) (*fetch.Response, error) {
	return &fetch.Response{Status: 200, Body: []byte{0, 1, 2}, ContentType: "application/octet-stream"}, nil
}
func TestPriorityCheck(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	rt := New(pool, &config.Config{CheckBatch: 5, CheckInterval: 24 * time.Hour})
	rt.Checker.Fetch = fixedCheck{}
	_, err := pool.Exec(ctx, `WITH r AS (insert into resources(title) values('batch') returning id)
 INSERT INTO resource_links(resource_id,canonical_url,raw_uri,provider,identity,check_due_at,manual_check_at)
 SELECT r.id,'https://fixture.invalid/file-'||i||'.zip','https://fixture.invalid/file-'||i||'.zip','direct',i::text,
 now()-interval '1 day'* (15-i),case when i=14 then now() end FROM r,generate_series(1,14)i`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{5, 10, 14} {
		if _, err := rt.handleCheckLinks(ctx, &jobs.Job{}); err != nil {
			t.Fatal(err)
		}
		var got int
		var targeted bool
		if err := pool.QueryRow(ctx, `select count(*),bool_or(identity='14' and manual_check_at is null) from resource_links where check_state='valid'`).Scan(&got, &targeted); err != nil || got != want || !targeted {
			t.Fatal(err, got, targeted)
		}
	}
}

func TestDuplicateReceipt(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	rt := New(pool, &config.Config{AutoPublish: true})
	if err := rt.Pipeline.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	q := jobs.Queue{Pool: pool, Owner: "test", Lease: time.Minute}
	id, _, err := jobs.Enqueue(ctx, pool, jobs.Spec{Kind: "online_search", Lane: jobs.LaneInteractive})
	if err != nil {
		t.Fatal(err)
	}
	j, err := q.Claim(ctx, jobs.LaneInteractive)
	if err != nil || j == nil {
		t.Fatal(err)
	}
	var task string
	if err := pool.QueryRow(ctx, `INSERT INTO search_tasks(id,job_id,keyword,query_key,status) VALUES(gen_random_uuid(),$1,'fixture','fixture','running') RETURNING id::text`, id).Scan(&task); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO sources(id,name,kind) VALUES('search-X','X','search')`)
	if err != nil {
		t.Fatal(err)
	}
	cs := netsearch.Candidates("X", []netsearch.Hit{{Key: "file", Title: "Fixture file", Links: []ingest.CandidateLink{{URI: "https://fixture.invalid/sample.zip"}}}})
	for i := 0; i < 2; i++ {
		batch := searchBatch{started: time.Now(), report: netsearch.EngineReport{Engine: "X"}}
		err = rt.commitSearchBatch(ctx, j, task, cs, &batch)
		if i == 0 && (err != nil || batch.report.New != 1) || i == 1 && (!errors.Is(err, pgx.ErrNoRows) || len(batch.committed) > 0) {
			t.Fatal(i, err, batch.report)
		}
	}
	var ok bool
	err = pool.QueryRow(ctx, `SELECT result_version=1 AND new_links=1 AND jsonb_array_length(progress->'reports')=1 AND (SELECT count(*) FROM search_evidence)=1 AND (SELECT count(*) FROM crawl_runs)=1 FROM search_tasks WHERE id=$1`, task).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("duplicate", err)
	}
}

func TestReceiptRetention(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	rt := New(pool, &config.Config{})
	_, err := pool.Exec(ctx, `INSERT INTO search_tasks(id,keyword,query_key,expires_at) SELECT gen_random_uuid(),'fixture','fixture',now()+CASE WHEN i=1002 THEN interval '1 hour' ELSE -interval '1 hour' END FROM generate_series(1,1002)i;
 INSERT INTO resources(title) VALUES('retained');
 INSERT INTO resource_links(resource_id,canonical_url,raw_uri,provider,identity) SELECT id,'https://fixture.invalid/f.zip','https://fixture.invalid/f.zip','direct','zip' FROM resources;
 INSERT INTO search_evidence(task_id,engine,link_id,version,generation) SELECT t.id,'X',l.id,1,1 FROM search_tasks t CROSS JOIN resource_links l`)
	if err != nil {
		t.Fatal(err)
	}
	var size int64
	if err := pool.QueryRow(ctx, `SELECT pg_total_relation_size('search_tasks')+pg_total_relation_size('search_evidence')`).Scan(&size); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err = rt.handleRetention(ctx, &jobs.Job{}); err != nil {
		t.Fatal(err)
	}
	t.Log("1002 tasks + evidence bytes", size, "retention", time.Since(start))
	var ok bool
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM search_tasks)=1 AND (SELECT count(*) FROM search_evidence)=1 AND (SELECT count(*) FROM resource_links)=1`).Scan(&ok); err != nil || !ok {
		t.Fatal(err, ok)
	}
}

func TestIsolatedRouteFailureIsNotAnOutage(t *testing.T) {
	now := time.Now()
	var d signals
	if d.observe(now, "blocked.invalid", syscall.ENETUNREACH, false) == "offline" {
		t.Fatal("single network unreachable")
	}
	if d.observe(now, "cdn.blocked.invalid", syscall.ENETUNREACH, false) == "offline" {
		t.Fatal("shared domain")
	}
	if d.observe(now, "independent.example", syscall.ENETUNREACH, false) != "offline" {
		t.Fatal("independent routes")
	}
	d.observe(now, "reachable.example", nil, false)
	d.observe(now, "a.example", syscall.ENETUNREACH, false)
	if d.observe(now, "b.example", syscall.EHOSTUNREACH, false) != "online" {
		t.Fatal("late failure hid success")
	}
}

func TestOriginReusedLinksFollowCanonicalOwner(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var ids []int64
	for _, title := range []string{"generic installer", "Blender release", "archive"} {
		var id int64
		err = tx.QueryRow(ctx, `WITH r AS (INSERT INTO resources(title,status) VALUES ($1,'published') RETURNING id)
  INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri)
  SELECT id,'direct',id::text,'https://example.org/file.zip','raw' FROM r RETURNING id`, title).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	got, err := matchingOriginLinks(ctx, tx, ids, "archive", netsearch.NewPlan("Blender", "en", "", "", ""))
	if err != nil || len(got) != 2 || got[0] == ids[0] || got[1] == ids[0] {
		t.Fatalf("got %v err %v", got, err)
	}
}

func TestRecentReleasePriority(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	rt := New(db, &config.Config{})
	if _, err := db.Exec(ctx, `insert into resources(title,category,manual_locks) select 'JVID 直播录屏 '||i,'video',case when i=510 then '{category}' else '{}' end::text[] from generate_series(1,510) i`); err != nil {
		t.Fatal(err)
	}
	if err := rt.Pipeline.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	rt.reclassifyOnRuleChange(ctx)
	rt.reclassifyOnRuleChange(ctx)
	var count int
	if err := db.QueryRow(ctx, `select count(*) from jobs where kind='reclassify' and payload ? 'ids'`).Scan(&count); err != nil || count != 10 {
		t.Fatal(count, err)
	}
	var j jobs.Job
	if err := db.QueryRow(ctx, `select payload from jobs where kind='reclassify' order by priority desc,id limit 1`).Scan(&j.Payload); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.handleReclassify(ctx, &j); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `select count(*) from resources where category='adult' and id between 460 and 509 and (select cursor_id from classifier_progress)=0`).Scan(&count); err != nil || count != 50 {
		t.Fatal(count, err)
	}
}
