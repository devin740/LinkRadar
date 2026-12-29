package web

import (
	"github.com/devin740/LinkRadar/internal/metrics"
	"github.com/devin740/LinkRadar/internal/testdb"
	"testing"
	"time"
)

func TestDashboardRestart(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	src := &Server{Pool: pool}
	at := time.Now().UTC().Truncate(time.Microsecond)
	src.saveDashboard(ctx, "overview:false", at, &metrics.Overview{GeneratedAt: at, Resources: 15})
	src.saveDashboard(ctx, "overview:false", at.Add(-time.Second), &metrics.Overview{GeneratedAt: at.Add(-time.Second), Resources: 4})
	src.saveDashboard(ctx, "resource-distribution", at, &resourceDistribution{AsOf: at, All: languageSeries{Total: 15}})
	src.saveDashboard(ctx, "detail", at, &metrics.Detail{GeneratedAt: at, Pages1h: 29})
	dst := &Server{Pool: pool}
	dst.restoreDashboard(ctx)
	if o := dst.loadOverview(false, true); o == nil || o.Resources != 15 || !o.GeneratedAt.Equal(at) {
		t.Fatalf("overview %+v", o)
	}
	if d := dst.distribution("en", true); d == nil || d.All.Total != 15 || d.All.Name != "All" {
		t.Fatalf("distribution %+v", d)
	}
	if d := dst.detail(ctx); d == nil || d.Pages1h != 29 {
		t.Fatal("detail missing")
	}
	if _, err := pool.Exec(ctx, `UPDATE dashboard_snapshots SET sampled_at=now()-interval '12 minutes'`); err != nil {
		t.Fatal(err)
	}
	expired := &Server{Pool: pool}
	expired.restoreDashboard(ctx)
	if len(expired.cache.m) != 0 {
		t.Fatal("restored stale dashboard")
	}
}

func TestLateCategoryPageAndOlderExactHit(t *testing.T) {
	s := &Server{Pool: testdb.New(t)}
	_, err := s.Pool.Exec(t.Context(), `INSERT INTO resources(title,search_tsv,category,created_at)
 SELECT CASE WHEN i=1 THEN 'Ubuntu' ELSE 'Ubuntu '||i END,to_tsvector('simple','Ubuntu'),'dataset',now()+i*interval '1 second' FROM generate_series(1,4010)i`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.list(t.Context(), Filter{Query: "Ubuntu", Language: "en"})
	if err != nil || !got.Capped || len(got.Cards) != 24 || got.Cards[0].Title != "Ubuntu" {
		t.Fatalf("exact hit lost: %v", err)
	}
	for _, sort := range []string{"language", "new"} {
		got, err := s.list(t.Context(), Filter{Category: "dataset", BrowseCategory: true, Sort: sort, Language: "en", Page: 170, PerPage: 24})
		if err != nil || got.Total != 4010 || got.Page != 168 || len(got.Cards) != 2 || got.Cards[0].Title != "Ubuntu 2" || got.Cards[1].Title != "Ubuntu" {
			t.Fatalf("last page %s: %+v %v", sort, got, err)
		}
	}
}

func TestMenuKeepsLastSuccessOnSettingsEdit(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	s := &Server{Pool: pool}
	items := make([]MenuItem, len(sections)+2)
	items[0] = MenuItem{Key: "video", Count: 98}
	s.saveDashboard(ctx, "menu", time.Now(), items)
	s.restoreDashboard(ctx)
	s.invalidate("")
	s.cache.mu.Lock()
	defer s.cache.mu.Unlock()
	e := s.cache.m["menu"]
	if e == nil || e.v.([]MenuItem)[0].Count != 98 || e.at.IsZero() || time.Since(e.at) < 5*time.Minute {
		t.Fatalf("lost stale menu: %v", e)
	}
	if s.cache.m["menu:filtered"] != nil {
		t.Fatal("unfiltered snapshot reused")
	}
}

func TestRestartCanShowYesterdayCountsWithoutReusingLiveStatus(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	src := &Server{Pool: pool}
	at := time.Now().UTC().Add(-25 * time.Minute).Truncate(time.Microsecond)
	items := make([]MenuItem, len(sections)+2)
	items[0] = MenuItem{Key: "video", Count: 73}
	src.saveDashboard(ctx, "menu:filtered", at, items)
	src.saveDashboard(ctx, "menu", at.Add(-24*time.Hour), items)
	src.saveDashboard(ctx, "overview:false", at, &metrics.Overview{GeneratedAt: at, Resources: 73})
	dst := &Server{Pool: pool}
	dst.restoreDashboard(ctx)
	e := dst.cache.m["menu:filtered"]
	if e == nil || !e.at.Equal(at) || len(dst.cache.m) != 1 {
		t.Fatalf("only the recent filtered menu may be restored: %v", dst.cache.m)
	}
	first := e.v.([]MenuItem)[0]
	if first.Pending || first.Count != 73 || first.SnapshotAt == nil || !first.SnapshotAt.Equal(at) {
		t.Fatalf("missing sampled category count: %+v", first)
	}
}

func TestObservedStarChanges(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	_, err := pool.Exec(ctx, `INSERT INTO repos(id,full_name,stars) VALUES (1,'test/a',80),(2,'test/b',4);
 INSERT INTO repo_star_history(repo_id,day,stars) VALUES
 (1,current_date-9,10),(1,current_date-7,40),(1,current_date,80),
 (1,current_date-3,100),(2,current_date-10,1),(2,current_date,4)`)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		var got int
		if err := pool.QueryRow(ctx, `SELECT coalesce(sum(delta),0) FROM repo_star_steps WHERE prior_day>=current_date-7 AND day<=current_date`).Scan(&got); err != nil || got != want {
			t.Fatalf("delta %v, want %v, %v", got, want, err)
		}
	}
	check(40)
	if _, err := pool.Exec(ctx, `UPDATE repo_star_history SET stars=20 WHERE repo_id=1 AND day=current_date`); err != nil {
		t.Fatal(err)
	}
	check(-20)
	ids, err := (&Server{Pool: pool}).rankedProjects("growth")
	if err != nil || len(ids) != 0 {
		t.Fatalf("no positive growth: %v %v", ids, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM repo_star_history WHERE day=current_date-7`); err != nil {
		t.Fatal(err)
	}
	check(-80)
	if _, err := pool.Exec(ctx, `DELETE FROM repos WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	check(0)
}

func TestPublisherRestartKeepsCustomRowsIndependent(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	src := &Server{Pool: pool}
	hosts := firstPublisherHosts()
	counts := map[string]seedCounts{hosts[0]: {Resources: 42}, hosts[1]: {Resources: 1}}
	now := time.Now().Add(-time.Second)
	src.saveDashboard(ctx, "publishers", now, publisherSnapshot{seedRevision(hosts), counts})
	dst := &Server{Pool: pool}
	dst.restoreDashboard(ctx)
	rows := map[string]*seedRow{hosts[0]: {}, hosts[1]: {Custom: true}}
	p := seedPanel{}
	dst.applySeedCounts(ctx, &p, rows, hosts, true)
	if rows[hosts[0]].Resources != 42 || rows[hosts[1]].Resources != 0 || p.Refreshing {
		t.Fatal("publisher counts missed or overwrote user site")
	}
	src.saveDashboard(ctx, "publishers", time.Now(), publisherSnapshot{"out-of-date", counts})
	fresh := &Server{Pool: pool}
	fresh.restoreDashboard(ctx)
	if len(fresh.cache.m) != 0 {
		t.Fatal("obsolete publisher list retained")
	}
}

func TestSavingSettingsDuringPublisherScan(t *testing.T) {
	bulk := &swrEntry{ready: make(chan struct{}), refreshing: true}
	s := &Server{}
	s.cache.m = map[string]*swrEntry{"seed-counts:publishers": bulk, "seed-counts:user": {refreshing: true}}
	s.invalidate("")
	if len(s.cache.m) != 1 || s.cache.m["seed-counts:publishers"] != bulk {
		t.Fatal("lost in-flight publisher scan or kept a user-specific result")
	}
}

func TestRestoredDashboardUsesLiveHeartbeats(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	old := &Server{Pool: pool}
	at := time.Now().UTC().Add(-20 * time.Second)
	old.saveDashboard(ctx, "overview:false", at, &metrics.Overview{GeneratedAt: at, Resources: 70, WorkersAlive: 2, DiskPaused: true})
	_, err := pool.Exec(ctx, `INSERT INTO worker_heartbeats(worker_id,role,version,started_at,seen_at,info) VALUES
	  ('retired','worker','old',now()-interval '1 day',now(),'{"stopped":true,"disk_paused":true}'),
	  ('new','worker','new',now(),now(),'{"disk_paused":false}')`)
	if err != nil {
		t.Fatal(err)
	}
	dst := &Server{Pool: pool}
	dst.restoreDashboard(ctx)
	o := dst.loadOverview(false, true)
	if o == nil || o.Resources != 70 || o.WorkersAlive != 1 || o.DiskPaused {
		t.Fatalf("cached heartbeat leaked across restart: %+v", o)
	}
	if _, err := pool.Exec(ctx, `UPDATE worker_heartbeats SET info='{"stopped":true}' WHERE worker_id='new'`); err != nil {
		t.Fatal(err)
	}
	dst.invalidate("live-workers")
	if got := dst.loadOverview(false, true); got.WorkersAlive != 0 || got.Level != metrics.Critical || o.WorkersAlive != 1 {
		t.Fatal("stopped worker still online or previous response mutated")
	}
}
