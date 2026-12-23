package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/devin740/LinkRadar/desktop/internal/pgmanager"
	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"github.com/devin740/LinkRadar/desktop/internal/testfeed"
	"github.com/devin740/LinkRadar/internal/clientapi"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/metadata"
	"github.com/devin740/LinkRadar/internal/worker"
	"github.com/google/uuid"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAutomaticCollection(t *testing.T) {
	bin := os.Getenv("LR_TEST_PG_BIN")
	if bin == "" {
		t.Skip("set LR_TEST_PG_BIN to run the isolated PostgreSQL test")
	}
	p, e := platform.Instance(t.TempDir(), uuid.NewString())
	if e != nil {
		t.Fatal(e)
	}
	l, e := p.Listen()
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	db, e := pgmanager.Open(ctx, p, bin, uuid.NewString())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = initialize(ctx, db.Pool, p.ID, true); e != nil {
		t.Fatal(e)
	}
	if e = seedRegistry(ctx, db.Pool); e != nil {
		t.Fatal(e)
	}
	var total, batches int
	if e = db.Pool.QueryRow(ctx, "SELECT count(*),(SELECT count(*) FROM registry_batches) FROM registry_current").Scan(&total, &batches); e != nil || total < 1 || total != len(strings.Split(strings.TrimSpace(metadata.Inventory()), "\n")) || batches != 1 {
		t.Fatal(total, batches, e)
	}
	t.Log("registered", total, "entries in one batch")
	var configured bool
	if err := db.Pool.QueryRow(ctx, `SELECT (SELECT count(*)=3 FROM sources WHERE id IN ('directory','webcrawl','github') AND enabled)
 AND NOT EXISTS(SELECT FROM sources WHERE kind IN ('search','native_dht','rss','netsearch') AND enabled)
 AND NOT EXISTS(SELECT FROM settings WHERE key='app' AND value @> '{"online_search_enabled":true}')`).Scan(&configured); err != nil || !configured {
		t.Fatal("unexpected collection defaults", err)
	}
	rt := worker.New(db.Pool, defaults())
	rt.Desktop = true
	closeServer, e := testfeed.Install(ctx, rt)
	if e != nil {
		t.Fatal(e)
	}
	defer closeServer()
	// Existing generic background jobs must not prevent feed and ingest jobs
	// from running. Simulate an unexpired pre-upgrade lease.
	for range rt.Cfg.WorkersBackground {
		if _, _, e = jobs.Enqueue(ctx, db.Pool, jobs.Spec{Kind: "discover", Priority: 40, Payload: map[string]string{"source_id": "slow"}}); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = db.Pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled) VALUES('slow','site','Blocked',false)`); e != nil {
		t.Fatal(e)
	}
	// A pre-upgrade queue item remains eligible for its normal claim.
	j, e := rt.Queue.ClaimBackground(ctx, "other")
	if e != nil || j == nil {
		t.Fatal(j, e)
	}
	api := &clientapi.API{WakeScheduler: rt.WakeScheduler, Pool: db.Pool, Settings: rt.Settings, LocalID: p.ID, Generation: "test", Secret: uuid.NewString()}
	read := func(path string) wire.Page {
		t.Helper()
		req := httptest.NewRequest("GET", wire.Prefix+path, nil)
		req.Header.Set("Authorization", "Bearer "+api.Secret)
		req.Header.Set("X-LinkRadar-Generation", api.Generation)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s status %d", path, w.Code)
		}
		var page wire.Page
		if e := json.Unmarshal(w.Body.Bytes(), &page); e != nil {
			t.Fatal(e)
		}
		return page
	}
	network := func(enabled bool) {
		t.Helper()
		var rev string
		if err := db.Pool.QueryRow(ctx, "SELECT xmin::text FROM settings WHERE key='app'").Scan(&rev); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("PUT", wire.Prefix+"/collection/network", strings.NewReader(fmt.Sprintf(`{"enabled":%t,"revision":"%s"}`, enabled, rev)))
		req.Header.Set("Authorization", "Bearer "+api.Secret)
		req.Header.Set("X-LinkRadar-Generation", api.Generation)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatal("network switch", w.Code)
		}
	}
	if read("/activity").Status == "running" {
		t.Fatal("no healthy worker")
	}
	network(false)
	done := make(chan error, 1)
	go func() { done <- rt.Run(ctx) }()
	defer func() {
		cancel()
		if e := <-done; e != nil {
			t.Error(e)
		}
	}()
	deadline := time.Now().Add(25 * time.Second)
	for !read("/activity").Activity.Healthy {
		if time.Now().After(deadline) {
			t.Fatal("missing heartbeat")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if v := read("/activity"); v.Status != "network_paused" || v.Activity.Paused {
		t.Fatalf("incorrect pause mode: %s", v.Status)
	}
	if read("/sources?tag=feed").Items[0].Run.Started != "" {
		t.Fatal("claimed job while offline")
	}
	network(true)
	// Interrupt the feed in flight. Releasing the network pause must make the
	// same job eligible, without turning cancellation into a source failure.
	for read("/sources?tag=feed").Items[0].Run.Job != "running" {
		if time.Now().After(deadline) {
			t.Fatal("no running feed")
		}
		time.Sleep(30 * time.Millisecond)
	}
	network(false)
	for read("/sources?tag=feed").Items[0].Run.Job == "running" {
		if time.Now().After(deadline) {
			t.Fatal("did not drain")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if read("/overview").Items[0].Count != 0 || read("/sources?tag=feed").Items[0].Count != 0 {
		t.Fatal("pause applied partial data or penalized source")
	}
	network(true)
	for {
		current := read("/activity")
		ov := read("/overview")
		if ov.Items[0].Count == 2 && current.Activity.Failed == 1 && current.Activity.Staged == 0 {
			if len(ov.Recent) != 2 || read("/catalog").Total != 2 || len(read("/resources/"+ov.Recent[0].ID).Items) == 0 {
				t.Fatal("counts without usable resources")
			}
			issues := read("/sources?check=issues")
			if issues.Total != 1 || issues.Items[0].ID != "test-blocked" || issues.Items[0].Run.Reason == "" {
				t.Fatal("missing source failure")
			}
			sources := read("/sources?tag=feed")
			if len(sources.Items) == 0 || sources.Items[0].Run.Created != 2 {
				t.Fatal("missing ingestion results")
			}
			t.Log("two RSS resources, usable links, failed source isolated")
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("collection timed out: %s %+v resources %d", current.Status, current.Activity, ov.Items[0].Count)
		}
		time.Sleep(250 * time.Millisecond)
	}
}
