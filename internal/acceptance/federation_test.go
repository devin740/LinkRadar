package acceptance

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/federation"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
	"github.com/devin740/LinkRadar/internal/worker"
)

// Scenario: a participant shares what it collected with a hub, the hub dedupes it into its own
// library, and another participant syncs the hub's library. Tokens gate every step.
func TestFederationShareAndSync(t *testing.T) {
	ctx := context.Background()
	cfg := testConfig(t)

	// ---- hub ----
	hubDB := testdb.New(t)
	hubSrv, err := web.New(hubDB, cfg)
	if err != nil {
		t.Fatal(err)
	}
	hub := httptest.NewServer(hubSrv.Handler())
	defer hub.Close()
	pushTok, pushHash := federation.NewToken()
	pullTok, pullHash := federation.NewToken()
	hubDB.Exec(ctx, `INSERT INTO sources (id, kind, name) VALUES ('peer-1','peer','共享实例 · A')`)
	hubDB.Exec(ctx, `INSERT INTO federation_peers (name, token_hash, can_push, can_pull, source_id) VALUES ('A',$1,true,false,'peer-1'), ('B',$2,false,true,'peer-1')`, pushHash, pullHash)

	push, _ := federation.NewClient(federation.Config{HubURL: hub.URL, Token: pushTok})
	if _, err := push.Push(ctx, nil); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("hub mode off must refuse: %v", err)
	}
	st := hubSrv.Settings // the hub's own store, so its settings cache is invalidated
	cur := st.Get(ctx)
	cur.HubEnabled = true
	if _, err := st.Save(ctx, cur); err != nil {
		t.Fatal(err)
	}

	// ---- participant A collects two resources, one of them also known to the hub ----
	aDB := testdb.New(t)
	addSource(t, aDB, "s1", "site", "https://example.com", nil)
	pa := ingest.New(aDB, ingest.Options{AutoPublish: true})
	pa.ReloadRules(ctx)
	for i, c := range []ingest.Candidate{
		{SourceID: "s1", ItemKey: "1", PageURL: "https://example.com/1", Title: "繁花 电视剧 4K", Meta: ingest.Meta{Size: 1 << 30},
			Links: []ingest.CandidateLink{{URI: "https://pan.baidu.com/s/1abcdefgh", Code: "ab12"}}},
		{SourceID: "s1", ItemKey: "2", PageURL: "https://example.com/2", Title: "某软件 v1.0",
			Links: []ingest.CandidateLink{{URI: "https://pan.quark.cn/s/0123456789ab"}}},
	} {
		if _, err := pa.Ingest(ctx, c); err != nil {
			t.Fatal(i, err)
		}
	}
	ph := ingest.New(hubDB, ingest.Options{AutoPublish: true})
	ph.ReloadRules(ctx)
	addSource(t, hubDB, "hubsite", "site", "https://other.example", nil)
	if _, err := ph.Ingest(ctx, ingest.Candidate{SourceID: "hubsite", ItemKey: "x", PageURL: "https://other.example/x", Title: "繁花",
		Links: []ingest.CandidateLink{{URI: "https://pan.baidu.com/s/1abcdefgh"}}}); err != nil {
		t.Fatal(err)
	}

	// A enables sharing; the scheduler runs the push source like any other source.
	aDB.Exec(ctx, `UPDATE sources SET enabled=true, next_run_at=now(), config=$1 WHERE id='fed-push'`,
		`{"hub_url":"`+hub.URL+`","token":"`+pushTok+`"}`)
	rtA := worker.New(aDB, cfg)
	if err := worker.ScheduleTickForTest(ctx, rtA); err != nil {
		t.Fatal(err)
	}
	runPending(t, rtA, jobs.LaneBackground)
	if n := count(t, hubDB, `SELECT count(*) FROM staged_items WHERE source_id='peer-1'`); n != 2 {
		t.Fatalf("hub staged %d items from A", n)
	}
	// Running again shares nothing new (cursor advanced).
	aDB.Exec(ctx, `UPDATE sources SET next_run_at=now() WHERE id='fed-push'`)
	worker.ScheduleTickForTest(ctx, rtA)
	runPending(t, rtA, jobs.LaneBackground)
	if n := count(t, hubDB, `SELECT count(*) FROM staged_items WHERE source_id='peer-1'`); n != 2 {
		t.Fatalf("second push re-sent items: %d", n)
	}

	// The hub ingests: the shared 繁花 link merges into the resource it already had.
	rtHub := worker.New(hubDB, cfg)
	hubDB.Exec(ctx, `INSERT INTO jobs (kind, lane, state, payload) VALUES ('ingest_staged','background','queued','{}')`)
	runPending(t, rtHub, jobs.LaneBackground)
	if n := count(t, hubDB, `SELECT count(*) FROM resources WHERE status='published'`); n != 2 {
		t.Fatalf("hub has %d resources, want 2 (one merged by link identity)", n)
	}
	if n := count(t, hubDB, `SELECT count(*) FROM link_codes c JOIN resource_links l ON l.id=c.link_id WHERE l.identity LIKE '%abcdefgh%' AND c.code='ab12'`); n != 1 {
		t.Fatal("shared extraction code not recorded")
	}

	// A push-only token may not sync; a sync token gets the hub's library.
	if _, err := push.Pull(ctx, "", 10); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("push token must not export: %v", err)
	}
	bad, _ := federation.NewClient(federation.Config{HubURL: hub.URL, Token: "lrf_wrong"})
	if _, err := bad.Pull(ctx, "", 10); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("wrong token must be refused: %v", err)
	}

	// ---- participant B syncs from the hub ----
	bDB := testdb.New(t)
	bDB.Exec(ctx, `UPDATE sources SET enabled=true, next_run_at=now(), config=$1 WHERE id='fed-pull'`,
		`{"hub_url":"`+hub.URL+`","token":"`+pullTok+`"}`)
	rtB := worker.New(bDB, cfg)
	worker.ScheduleTickForTest(ctx, rtB)
	runPending(t, rtB, jobs.LaneBackground)
	bDB.Exec(ctx, `INSERT INTO jobs (kind, lane, state, payload) VALUES ('ingest_staged','background','queued','{}')`)
	runPending(t, rtB, jobs.LaneBackground)
	if n := count(t, bDB, `SELECT count(*) FROM resources WHERE status='published'`); n != 2 {
		t.Fatalf("B synced %d resources, want 2", n)
	}
	// B never shares data it only got from the hub.
	if b, err := federation.Export(ctx, bDB, "", 100, true); err != nil || len(b.Items) != 0 {
		t.Fatalf("synced data would be echoed back: %d %v", len(b.Items), err)
	}
}
