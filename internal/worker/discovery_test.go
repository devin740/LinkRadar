package worker

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestPrivateRepoExcludedAndRestrictedEngineRests(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	rt := &Runtime{Pool: pool}
	a := githubAdapter{rt: rt}
	saved, created, err := a.store(ctx, []ghRepo{{ID: 10, FullName: "example/private", Private: true}, {ID: 11, FullName: "example/open", Topics: []string{"database"}}})
	if err != nil || saved != 1 || created != 1 {
		t.Fatalf("saved %d created %d %v", saved, created, err)
	}
	var name string
	if err := pool.QueryRow(ctx, "SELECT full_name FROM repos").Scan(&name); err != nil || name != "example/open" {
		t.Fatalf("%s %v", name, err)
	}
	e := netsearch.ByID(configuredFixtures())["hashcards"]
	rt.Engines = []netsearch.Engine{e}
	_, err = pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,interval_seconds,cooldown_seconds) VALUES($1,'search','fixture',true,900,1800)`, netsearch.SourceID(e.ID()))
	if err != nil {
		t.Fatal(err)
	}
	if len(rt.EnabledEngines(ctx)) != 0 {
		t.Fatal("external dispatch without consent")
	}
	if _, err = pool.Exec(ctx, `INSERT INTO sources(id,kind,name,config) VALUES ('netsearch','netsearch','test consent','{"external_search":true}')`); err != nil {
		t.Fatal(err)
	}
	if len(rt.EnabledEngines(ctx)) != 1 {
		t.Fatal("engine disabled before test")
	}
	if err := recordEngineRun(ctx, pool, time.Now(), netsearch.EngineReport{Engine: e.ID(), Error: "access_restricted (200)"}, 0, 0, nil, 0); err != nil {
		t.Fatal(err)
	}
	if len(rt.EnabledEngines(ctx)) != 0 {
		t.Fatal("challenge did not trigger cooldown")
	}
}

func TestDailyLeaderboardDoesNotResetBackfill(t *testing.T) {
	c := ghCursor{Query: "stars:70..80", Page: 6, Cycle: 3}
	day := time.Date(2026, 11, 21, 1, 0, 0, 0, time.UTC)
	for k := 0; k < 12; k++ {
		q, page := c.dailyQuery(day)
		if q == "" || page != k%10+1 {
			t.Fatalf("daily request %d: %q page %d", k, q, page)
		}
		c.RefreshPage++
	}
	if q, _ := c.dailyQuery(day); q != "" {
		t.Fatal("daily budget reused")
	}
	if _, page := c.dailyQuery(day.Add(24 * time.Hour)); page != 1 || c.Query != "stars:70..80" || c.Page != 6 || c.Cycle != 3 {
		t.Fatalf("cursor changed: %+v", c)
	}
}

func TestRepoNameReuseDoesNotAbortPage(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	a := githubAdapter{rt: &Runtime{Pool: pool}}
	save := func(wantSaved, wantCreated int, items ...ghRepo) {
		t.Helper()
		saved, created, err := a.store(ctx, items)
		if err != nil || saved != wantSaved || created != wantCreated {
			t.Fatalf("saved=%d created=%d err=%v", saved, created, err)
		}
	}
	original := ghRepo{ID: 10, FullName: "sample/tool", Stars: 12}
	reused := ghRepo{ID: 20, FullName: "sample/tool", Stars: 55}
	other := ghRepo{ID: 30, FullName: "other/repo", Stars: 3}
	save(1, 1, original)
	save(1, 1, reused, other)
	// A different existing ID also cannot take over the name on update.
	save(0, 0, ghRepo{ID: 30, FullName: "sample/tool", Stars: 99})
	var correct bool
	err := pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM repos)=2 AND
		EXISTS(SELECT FROM repos WHERE id=10 AND full_name='sample/tool' AND stars=12) AND
		EXISTS(SELECT FROM repos WHERE id=30 AND full_name='other/repo' AND stars=3) AND
		NOT EXISTS(SELECT FROM repo_star_history WHERE repo_id=20) AND
		EXISTS(SELECT FROM repo_discoveries WHERE full_name='sample/tool' AND next_at>now())`).Scan(&correct)
	if err != nil || !correct {
		t.Fatalf("conflicting names must be deferred without moving star history: %v", err)
	}
	original.FullName = "sample/renamed"
	save(2, 1, original, reused)
}

// Simulate concurrent exhaustion without any requests to GitHub. The
// second reservation shows that a paused core check did not end the run.
func TestGitHubCorePausePreservesVerificationAndAttemptsSearch(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	pool := testdb.New(t)
	ctx := context.Background()
	_, err := pool.Exec(ctx, `INSERT INTO repo_discoveries(full_name,discovered_from) VALUES ('example/project','test');
		INSERT INTO host_throttle(host,blocked_until) VALUES
		 ('api.github.com#core',now()+interval '5 minutes'),
		 ('api.github.com#search',now()+interval '3 minutes')`)
	if err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{Pool: pool, Fetch: fetch.New(pool, 1024, "test", false), Search: &netsearch.Client{Pool: pool}}
	res, err := (&githubAdapter{rt}).Discover(ctx, &sources.Env{}, "incremental", nil)
	if fetch.KindOf(err) != fetch.KindRateLimited || res.Stats.Requests != 2 || !res.Partial || len(res.Cursor) == 0 {
		t.Fatalf("search not attempted: %+v %v", res, err)
	}
	var pending bool
	if err := pool.QueryRow(ctx, `SELECT attempts=0 AND next_at<=now() FROM repo_discoveries WHERE full_name='example/project'`).Scan(&pending); err != nil || !pending {
		t.Fatalf("throttle penalized the repo: %v", err)
	}
}

func TestGitHubSearchWindowPacing(t *testing.T) {
	now := time.Unix(1000, 0)
	resp := &fetch.Response{Header: http.Header{}}
	resp.Header.Set("X-RateLimit-Reset", "1058")
	for n, want := range map[string]time.Duration{"0": 60 * time.Second, "3": 15 * time.Second, "9": 6 * time.Second, "-1": 0, "": 0} {
		resp.Header.Set("X-RateLimit-Remaining", n)
		if got := githubPageDelay(resp, now); got != want {
			t.Fatalf("%s remaining: %s != %s", n, got, want)
		}
	}
}

func TestGitHubRecentLeadsShareExistingBudget(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	a := &githubAdapter{rt: &Runtime{Pool: pool}}
	_, err := pool.Exec(ctx, `INSERT INTO sources(id,name,kind,enabled,config) VALUES
	 ('webcrawl','web','webcrawl',true,'{"auto_crawl":true}'),
	 ('directory','directory','directory',true,'{}')
	 ON CONFLICT (id) DO UPDATE SET enabled=true,config=excluded.config;
	 INSERT INTO directory_frontier(host,url,priority,origin,resource_lead)
	 VALUES ('new.example','https://new.example/',2,'start',true);
	 INSERT INTO repo_discoveries(full_name,discovered_from,next_at,attempts) VALUES
	  ('ordinary/first','other',now()-interval '3 days',0),
	  ('ordinary/second','other',now()-interval '2 days',0),
	  ('recent/delayed','new.example',now()+interval '1 day',0),
	  ('recent/retry','new.example',now()-interval '9 hours',1),
	  ('recent/fresh','new.example',now()-interval '1 hour',0),
	  ('recent/second','new.example',now(),0)`)
	if err != nil {
		t.Fatal(err)
	}
	check := func(oldest bool, want ...string) {
		t.Helper()
		got, err := a.projectLeads(ctx, len(want), oldest)
		if err != nil || len(got) != len(want) {
			t.Fatalf("queue %v: %v", got, err)
		}
		seen := map[string]bool{}
		for i, item := range got {
			if item.Name != want[i] || seen[item.Name] || item.Site != (item.Name[:6] == "recent") {
				t.Fatalf("got %v, want %v", got, want)
			}
			seen[item.Name] = true
		}
	}
	check(false, "recent/fresh")
	check(true, "ordinary/first")
	check(false, "recent/fresh", "ordinary/first")
	check(false, "recent/fresh", "recent/second", "ordinary/first", "ordinary/second")
	if _, err := pool.Exec(ctx, `UPDATE sources SET enabled=false WHERE id='directory'`); err != nil {
		t.Fatal(err)
	}
	check(false, "ordinary/first", "ordinary/second")
	if _, err := pool.Exec(ctx, `DELETE FROM repo_discoveries WHERE discovered_from='other'`); err != nil {
		t.Fatal(err)
	}
	check(false, "recent/retry", "recent/fresh", "recent/second")
}

func TestGitHubRetiresResolvedLeadsWithoutDroppingConflicts(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	a := githubAdapter{rt: &Runtime{Pool: pool}}
	_, err := pool.Exec(ctx, `INSERT INTO repo_discoveries(full_name,discovered_from) VALUES
	 ('study/next','sample.example'),('study/reused','sample.example'),('study/new','sample.example');
	 INSERT INTO repos(id,full_name) VALUES (91,'study/reused')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.store(ctx, []ghRepo{{ID: 92, FullName: "Study/Next"}, {ID: 93, FullName: "study/reused"}}); err != nil {
		t.Fatal(err)
	}
	var ok bool
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM repo_discoveries)=2
	 AND EXISTS (SELECT FROM repo_discoveries WHERE full_name='study/reused' AND next_at>now())
	 AND EXISTS (SELECT FROM repo_discoveries WHERE full_name='study/new')`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("ordinary search should release only the resolved slot, %v", err)
	}
}

func TestGitHubReconcilesOldLeadsOncePerDay(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	a := githubAdapter{rt: &Runtime{Pool: pool}}
	_, err := pool.Exec(ctx, `INSERT INTO repo_discoveries(full_name,discovered_from) VALUES
	 ('old/resolved','first.example'),('old/delayed','first.example'),('old/conflict','github-name-conflict'),('old/new','first.example');
	 UPDATE repo_discoveries SET next_at=now()+interval '1 day' WHERE full_name='old/delayed';
	 INSERT INTO repos(id,full_name) VALUES (101,'Old/Resolved'),(102,'Old/Delayed'),(103,'old/conflict')`)
	if err != nil {
		t.Fatal(err)
	}
	var cur ghCursor
	// No anonymous allowance is available in this fixture.
	_, _, requests, err := a.discovered(ctx, fetch.Options{}, 1, &cur, &sources.Stats{})
	if err != nil || requests != 0 || cur.ReconciledDay == "" {
		t.Fatalf("reconcile: %v %d %v", cur, requests, err)
	}
	var ok bool
	err = pool.QueryRow(ctx, `SELECT count(*)=3 AND bool_and(full_name<>'old/resolved') FROM repo_discoveries`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("incorrectly reconciled queue: %v", err)
	}
}
