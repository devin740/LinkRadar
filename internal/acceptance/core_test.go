package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
	"github.com/devin740/LinkRadar/internal/worker"
	"github.com/jackc/pgx/v5/pgxpool"
)

const term = "LR-Fixture"

type fixtureEngine struct {
	*fakeEngine
	base string
}

func (e fixtureEngine) Search(ctx context.Context, c *netsearch.Client, q string) ([]netsearch.Hit, error) {
	res, err := c.Do(ctx, "GET", e.base+"/"+e.id+"?q="+url.QueryEscape(q), nil, nil)
	if err != nil {
		return nil, err
	}
	var h []netsearch.Hit
	err = json.Unmarshal(res.Body, &h)
	return h, err
}

type fixture struct {
	pool      *pgxpool.Pool
	rt        *worker.Runtime
	h         http.Handler
	calls     atomic.Int32
	release   chan struct{}
	once      sync.Once
	recovered atomic.Bool
	latency   atomic.Int32
}

func (f *fixture) unblock() { f.once.Do(func() { close(f.release) }) }
func hit(id string) netsearch.Hit {
	return netsearch.Hit{Key: id, Title: term + " " + id, Links: []ingest.CandidateLink{{URI: "https://pan.quark.cn/s/fixture0000" + strings.ToLower(id)}}}
}
func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{pool: testdb.New(t), release: make(chan struct{})}
	if t.Name() == "TestRoundsBrowser" {
		if _, e := f.pool.Exec(t.Context(), `INSERT INTO search_queries(query_key,keyword,last_results) VALUES('lr-fixture','LR-Fixture',1); INSERT INTO hot_minutes(query_key) VALUES('lr-fixture')`); e != nil {
			t.Fatal(e)
		}
	}
	cfg := testConfig(t)
	if _, e := f.pool.Exec(t.Context(), `INSERT INTO settings(key,value) VALUES('app','{"online_search_enabled":true}') ON CONFLICT(key) DO UPDATE SET value=settings.value||excluded.value`); e != nil {
		t.Fatal(e)
	}
	s, err := web.New(f.pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	f.h = s.Handler()
	f.rt = worker.New(f.pool, cfg)
	if err := f.rt.Pipeline.ReloadRules(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"X", "Y"} {
		addEngineSource(t, f.pool, id)
		var n atomic.Int32
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if q := r.URL.Query().Get("q"); q != term && q != "LastFixture" {
				t.Errorf("unexpected outgoing query %q", q)
			}
			f.calls.Add(1)
			var hits []netsearch.Hit
			if wait := f.latency.Load(); wait > 0 {
				if id == "X" {
					hits = []netsearch.Hit{hit("B"), hit("C")}
				} else {
					time.Sleep(time.Duration(wait) * time.Millisecond)
					hits = []netsearch.Hit{hit("C"), hit("D")}
				}
			} else {
				switch n.Add(1) {
				case 1:
					if id == "X" {
						hits = []netsearch.Hit{hit("B"), hit("C")}
					} else {
						select {
						case <-f.release:
						case <-r.Context().Done():
							return
						}
						hits = []netsearch.Hit{hit("C"), hit("D")}
					}
				case 2:
					if id == "X" {
						hits = []netsearch.Hit{hit("E")}
					}
				}
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(hits)
		}))
		t.Cleanup(up.Close)
		f.rt.Engines = append(f.rt.Engines, fixtureEngine{&fakeEngine{id: id}, up.URL})
	}
	t.Cleanup(f.unblock)
	for _, id := range []string{"A", "B"} {
		h := hit(id)
		if id == "B" {
			h.Links = append(h.Links, ingest.CandidateLink{URI: "https://pan.baidu.com/s/1oldfixture"})
		} else {
			h.Title = term
		}
		if _, err := f.rt.Pipeline.Ingest(t.Context(), netsearch.Candidates("X", []netsearch.Hit{h})[0]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.pool.Exec(t.Context(), `update resource_links set check_state='valid' where provider like '%baidu%'`); err != nil {
		t.Fatal(err)
	}
	return f
}
func (f *fixture) send(method, path, body, user string, partial bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: "lr-search", Value: strings.Repeat(user, 64)})
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if partial {
		r.Header.Set("X-LR-Partial", "1")
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}
func (f *fixture) submit(t *testing.T, key string) string {
	w := f.send("POST", "/api/search/online", "q="+term+"&request_id="+key, "a", false)
	var res struct {
		ID string `json:"task_id"`
	}
	if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.ID == "" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return res.ID
}
func (f *fixture) check(t *testing.T, id, letters string) {
	t.Helper()
	w := f.send("GET", "/api/search/tasks/"+id, "", "a", false)
	var res struct {
		Found   int
		Results []struct {
			Title, Check string
			Providers    []string
		}
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Found != len(letters) || len(res.Results) != len(letters) {
		t.Fatalf("want %q: %d %s", letters, w.Code, w.Body)
	}
	seen := map[string]bool{}
	for _, r := range res.Results {
		v := strings.TrimPrefix(r.Title, term+" ")
		if len(v) != 1 || seen[v] || !strings.Contains(letters, v) || len(r.Providers) != 1 || r.Check == "有效" {
			t.Fatalf("unexpected result %+v", r)
		}
		seen[v] = true
	}
	w = f.send("GET", "/search?task="+strings.Replace(id, "?", "&", 1), "", "a", true)
	if w.Code != 200 || strings.Contains(w.Body.String(), "<html") || strings.Count(w.Body.String(), `class="res-card"`) != len(letters) {
		t.Fatalf("fragment %d %.500s", w.Code, w.Body.String())
	}
}
func TestRounds(t *testing.T) {
	f := setup(t)
	r1 := f.submit(t, "first")
	done := make(chan bool)
	go func() { runPending(t, f.rt, jobs.LaneInteractive); close(done) }()
	for until := time.Now().Add(6 * time.Second); count(t, f.pool, "select count(*) from search_evidence") < 2; {
		if time.Now().After(until) {
			t.Fatal("missing first batch")
		}
		time.Sleep(25 * time.Millisecond)
	}
	b := hit("B")
	b.Links = append(b.Links, ingest.CandidateLink{URI: "https://pan.baidu.com/s/1mirrorfixture"})
	if _, err := f.rt.Pipeline.Ingest(t.Context(), netsearch.Candidates("X", []netsearch.Hit{b})[0]); err != nil {
		t.Fatal(err)
	}
	if tag, err := f.pool.Exec(t.Context(), `UPDATE resource_links SET check_state='valid' WHERE provider like '%baidu%'`); err != nil || tag.RowsAffected() != 2 {
		t.Fatalf("S01 %v %v", tag, err)
	}
	f.check(t, r1, "BC")
	f.check(t, r1+"?check=valid", "")
	detail := fmt.Sprintf("/r/%d?task=%s&v=1", count(t, f.pool, "SELECT id FROM resources WHERE title=$1", b.Title), r1)
	if w := f.send("GET", detail, "", "a", false); w.Code != 200 || strings.Contains(w.Body.String(), "mirrorfixture") || strings.Contains(w.Body.String(), "oldfixture") || !strings.Contains(w.Body.String(), "fixture0000b") {
		t.Fatal("round leaked historical mirrors", w.Code)
	}
	if w := f.send("GET", detail, "", "b", false); w.Code != 404 {
		t.Fatal("cross-owner detail", w.Code)
	}
	f.check(t, r1+"?provider=baidu", "")
	f.unblock()
	<-done
	f.check(t, r1, "BCD")
	if f.calls.Load() != 2 || count(t, f.pool, "select count(*) from search_evidence") != 4 || count(t, f.pool, "select count(distinct link_id) from search_evidence") != 3 || count(t, f.pool, "select count(*) from resources") != 4 || count(t, f.pool, "select new_links from search_tasks") != 2 {
		t.Fatal("R1 receipts")
	}
	for i, want := range []string{"E", ""} {
		id := f.submit(t, fmt.Sprint(i))
		runPending(t, f.rt, jobs.LaneInteractive)
		f.check(t, id, want)
		if f.calls.Load() != int32(4+2*i) || count(t, f.pool, "select count(*) from search_evidence where task_id=$1", id) != len(want) {
			t.Fatal("round mismatch")
		}
	}
	if _, err := f.pool.Exec(t.Context(), `update resource_links set status='hidden' where identity='fixture0000b'`); err != nil {
		t.Fatal(err)
	}
	f.check(t, r1, "CD")
	for _, test := range []struct {
		path    string
		partial bool
	}{{"/search?task=" + r1, false}, {"/search?task=" + r1, true}, {"/api/search/tasks/" + r1, false}} {
		w := f.send("GET", test.path, "", "b", test.partial)
		if w.Code != 404 || strings.Contains(w.Body.String(), term) || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatal("foreign receipt", test.path, w.Code)
		}
	}
}
func TestIntent(t *testing.T) {
	f := setup(t)
	ids := make(chan string, 2)
	for range 2 {
		go func() { ids <- f.submit(t, "once") }()
	}
	id := <-ids
	if id != <-ids {
		t.Fatal("not idempotent")
	}
	if f.send("POST", "/api/search/online", "q=diff&request_id=once", "a", false).Code != 409 {
		t.Fatal("semantic conflict")
	}
	w := f.send("POST", "/api/search/online", "q="+term+"&request_id=once", "b", false)
	if w.Code != 202 || count(t, f.pool, "select count(*) from search_tasks") != 2 || count(t, f.pool, "select sum(count) from rate_counters where key like 'online:%'") != 2 {
		t.Fatal("S03")
	}
	for _, path := range []string{"/api/search/tasks/" + id, "/search?task=" + id} {
		for _, partial := range []bool{false, true} {
			if w := f.send("GET", path, "", "b", partial); w.Code != 404 {
				t.Fatal("cross-session read")
			}
		}
	}
}
func TestRoundsBrowser(t *testing.T) {
	if os.Getenv("LR_CORE_BROWSER") == "" {
		t.Skip("set LR_CORE_BROWSER with local playwright and Chrome")
	}
	f := setup(t)
	f.rt.Probe = func(context.Context) string {
		if f.recovered.Load() {
			return "online"
		}
		return "offline"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/control", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("op") {
		case "release":
			f.unblock()
		case "offline":
			_, err := f.pool.Exec(t.Context(), `insert into search_exits(worker,route,stamp,state) values($1,'fake',nextval('search_stamp'),'offline') on conflict(worker) do update set state='offline',stamp=nextval('search_stamp'),checked=now()`, f.rt.Owner)
			if err != nil {
				t.Error(err)
			}
		case "recover":
			f.recovered.Store(true)
			_, err := f.pool.Exec(t.Context(), "update search_exits set recheck=true")
			if err != nil {
				t.Error(err)
			}
		}
		fmt.Fprint(w, f.calls.Load())
	})
	mux.Handle("/", f.h)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go f.rt.MonitorExit(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			runPending(t, f.rt, jobs.LaneInteractive)
			time.Sleep(50 * time.Millisecond)
		}
	}()
	cmd := exec.CommandContext(ctx, "node", "testdata/rounds.cjs", srv.URL)
	out, err := cmd.CombinedOutput()
	cancel()
	f.unblock()
	<-done
	if err != nil {
		t.Fatalf("%s %v", out, err)
	}
	if count(t, f.pool, `select count(*) from search_tasks where keyword='OnlyOffline'`) != 0 || count(t, f.pool, `select count(*) from search_tasks where keyword='LastFixture'`) != 1 {
		t.Fatal("offline privacy")
	}
}

func TestRoundsVariants(t *testing.T) {
	f := setup(t)
	// The original Y is still blocked when the second worker runs R2.
	r1 := f.submit(t, "first")
	j, err := f.rt.Queue.Claim(t.Context(), jobs.LaneInteractive)
	if err != nil || j == nil {
		t.Fatal(err)
	}
	done := make(chan bool)
	go func() { worker.RunJobForTest(t.Context(), f.rt, j); close(done) }()
	for until := time.Now().Add(5 * time.Second); count(t, f.pool, "select count(*) from search_evidence") != 2 || f.calls.Load() != 2; {
		if time.Now().After(until) {
			t.Fatal("first batch")
		}
		time.Sleep(25 * time.Millisecond)
	}
	second := f.submit(t, "second")
	runPending(t, f.rt, jobs.LaneInteractive)
	f.check(t, second, "E")
	f.unblock()
	<-done
	f.check(t, second, "E")
	f.check(t, r1, "BCD")
	// Re-delivery of an already finished job cannot change business counters.
	worker.RunJobForTest(t.Context(), f.rt, j)
	if count(t, f.pool, "select count(*) from search_evidence where task_id=$1", r1) != 4 || f.calls.Load() != 4 {
		t.Fatal("S02")
	}
	data := make([]netsearch.Hit, 120)
	for i := range data {
		data[i] = hit(fmt.Sprintf("item%03d", i))
	}
	f.rt.Engines = []netsearch.Engine{&fakeEngine{id: "X", hits: data}, &fakeEngine{id: "Y"}}
	id := f.submit(t, "many")
	runPending(t, f.rt, jobs.LaneInteractive)
	ids := map[int64]bool{}
	for i, n := range []int{100, 20} {
		w := f.send("GET", fmt.Sprintf("/api/search/tasks/%s?page=%d", id, i+1), "", "a", false)
		var v struct {
			Total   int `json:"visible_total"`
			Results []struct{ ID int64 }
		}
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Total != 120 || len(v.Results) != n {
			t.Fatalf("S09 %.400s", w.Body.String())
		}
		for _, r := range v.Results {
			ids[r.ID] = true
		}
	}
	if len(ids) != 120 {
		t.Fatal(len(ids))
	}
	f.rt.Engines = []netsearch.Engine{&fakeEngine{id: "X", hits: []netsearch.Hit{hit("E")}, err: fmt.Errorf("timeout")}, &fakeEngine{id: "Y"}}
	id = f.submit(t, "partial")
	runPending(t, f.rt, jobs.LaneInteractive)
	f.check(t, id, "E")
	if count(t, f.pool, "select count(*) from search_tasks where id=$1 and status='partial'", id) != 1 {
		t.Fatal("S07")
	}
}
func TestRoundsFrozen(t *testing.T) {
	f := setup(t)
	f.rt.Engines = []netsearch.Engine{&fakeEngine{id: "X", hits: []netsearch.Hit{hit("B"), hit("C"), hit("D")}}, &fakeEngine{id: "Y", delay: time.Second, hits: []netsearch.Hit{hit("Z")}}}
	id := f.submit(t, "freeze")
	done := make(chan bool)
	go func() { runPending(t, f.rt, jobs.LaneInteractive); close(done) }()
	get := func(query string) []string {
		w := f.send("GET", "/api/search/tasks/"+id+"?per_page=2&"+query, "", "a", false)
		var v struct{ Results []struct{ Title string } }
		if json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatal(w.Body)
		}
		var titles []string
		for _, r := range v.Results {
			titles = append(titles, r.Title)
		}
		return titles
	}
	for until := time.Now().Add(4 * time.Second); count(t, f.pool, "select count(*) from search_evidence") == 0; {
		if time.Now().After(until) {
			t.Fatal("no batch")
		}
		time.Sleep(25 * time.Millisecond)
	}
	one := get("page=1")
	<-done
	two := get("page=2&v=1")
	if len(one) != 2 || len(two) != 1 || two[0] == one[0] || two[0] == one[1] || strings.Contains(fmt.Sprint(one, two), " Z") {
		t.Fatalf("S04 %v %v", one, two)
	}
	f.check(t, id, "BCDZ")
}

func TestOfflineRecheck(t *testing.T) {
	f := setup(t)
	_, e := f.pool.Exec(t.Context(), `INSERT INTO search_exits(worker,route,stamp,state) VALUES($1,'local',nextval('search_stamp'),'offline')`, f.rt.Owner)
	if e != nil {
		t.Fatal(e)
	}
	f.rt.Probe = func(context.Context) string { return "online" }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go f.rt.MonitorExit(ctx)
	id := f.submit(t, "fresh")
	f.unblock()
	runPending(t, f.rt, jobs.LaneInteractive)
	f.check(t, id, "BCD")
	if f.calls.Load() != 2 {
		t.Fatal("fresh request skipped")
	}
}
func TestIntentPrivacy(t *testing.T) {
	f := setup(t)
	filename := "2026software01os22" + strings.Repeat("example", 7)
	local := f.send("POST", "/api/search/online", "q="+filename, "a", false)
	if local.Code != 200 || !strings.Contains(local.Body.String(), `"scope":"library"`) || strings.Contains(local.Body.String(), filename) || count(t, f.pool, `SELECT count(*) FROM search_tasks`) != 0 {
		t.Fatal("long identifier must remain local", local.Code)
	}
	for _, q := range []string{"提取码 4567", "token=fixture", "abc Bearer xxx", strings.Repeat("字", 61)} {
		if r := f.send("POST", "/api/search/online", "q="+url.QueryEscape(q), "a", false); r.Code != 400 {
			t.Fatalf("unsafe input HTTP %d", r.Code)
		}
	}
	for _, q := range []string{"字", strings.Repeat("字", 60)} {
		if r := f.send("POST", "/api/search/online", "q="+url.QueryEscape(q), "a", false); r.Code != 202 {
			t.Fatalf("valid input HTTP %d", r.Code)
		}
	}
	id := f.submit(t, "cancel")
	var job int64
	if err := f.pool.QueryRow(t.Context(), "select job_id from search_tasks where id=$1", id).Scan(&job); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Cancel(t.Context(), f.pool, job); err != nil {
		t.Fatal(err)
	}
	if count(t, f.pool, "select count(*) from search_tasks where id=$1 and reason_code='job_cancelled' and finished_at is not null", id) != 1 {
		t.Fatal("cancelled task")
	}
}

func TestOfflineReplay(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := f.pool.Exec(ctx, `INSERT INTO search_exits(worker,route,stamp,state) VALUES($1,'local',nextval('search_stamp'),'offline')`, f.rt.Owner); err != nil {
		t.Fatal(err)
	}
	f.rt.Probe = func(context.Context) string { return "offline" }
	go f.rt.MonitorExit(ctx)
	for _, q := range []string{"OfflineExample", "OfflineExample", "Changed"} {
		w := f.send("POST", "/search", "scope=online&q="+q+"&request_id=off-fixture", "a", false)
		if q == "Changed" && w.Code != 409 || q != "Changed" && (w.Code != 303 || strings.Contains(w.Header().Get("Location"), q)) {
			t.Fatal(w.Code)
		}
	}
	if count(t, f.pool, "select submissions from search_window") != 1 || count(t, f.pool, "select replays from search_window") != 1 || count(t, f.pool, "select count(*) from search_tasks") != 0 || f.calls.Load() != 0 {
		t.Fatal("offline replay")
	}
}

// Opt-in. Uses only loopback sources. Latencies end at a rendered server
// fragment, excluding browser timer and paint. Each profile gets a fresh DB.
func TestRoundLatency(t *testing.T) {
	if os.Getenv("LR_LATENCY") == "" {
		t.Skip("set LR_LATENCY for repeated measurements")
	}
	for _, profile := range []string{"idle", "writer", "slow"} {
		t.Run(profile, func(t *testing.T) {
			f := setup(t)
			f.latency.Store(20)
			if profile == "slow" {
				f.latency.Store(180)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if profile == "writer" {
				done := make(chan struct{})
				defer func() { cancel(); <-done }()
				go func() {
					defer close(done)
					tick := time.NewTicker(20 * time.Millisecond)
					defer tick.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-tick.C:
							if _, e := f.pool.Exec(ctx, `INSERT INTO resources(title) VALUES('writer')`); e != nil && ctx.Err() == nil {
								t.Error(e)
								return
							}
						}
					}
				}()
			}
			var first, full, local []int64
			for i := 0; i < 100; i++ {
				// Respect the same 60/minute limit when starting near a window boundary.
				if i > 0 && i%55 == 0 {
					var n int
					if e := f.pool.QueryRow(ctx, `SELECT coalesce(max(count),0) FROM rate_counters WHERE key LIKE 'online:%' AND window_start=date_trunc('minute',now())`).Scan(&n); e != nil {
						t.Fatal(e)
					}
					if n >= 15 {
						time.Sleep(time.Until(time.Now().Truncate(time.Minute).Add(time.Minute)) + 100*time.Millisecond)
					}
				}
				start := time.Now()
				id := f.submit(t, fmt.Sprintf("bench-%d", i))
				job, e := f.rt.Queue.Claim(ctx, jobs.LaneInteractive)
				if e != nil || job == nil {
					t.Fatal(e)
				}
				done := make(chan struct{})
				go func() { defer close(done); worker.RunJobForTest(ctx, f.rt, job) }()
				for count(t, f.pool, "select count(*) from search_evidence where task_id=$1", id) < 1 {
					if time.Since(start) > 5*time.Second {
						t.Fatal("no first batch")
					}
					time.Sleep(2 * time.Millisecond)
				}
				path := "/search?task=" + id
				w := f.send("GET", path, "", "a", true)
				if w.Code != 200 || strings.Count(w.Body.String(), `class="res-card"`) < 2 {
					t.Fatal("first batch", i, w.Code)
				}
				first = append(first, time.Since(start).Microseconds())
				<-done
				w = f.send("GET", path, "", "a", true)
				if w.Code != 200 || strings.Count(w.Body.String(), `class="res-card"`) != 3 || !strings.Contains(w.Body.String(), `data-status="completed"`) {
					t.Fatal("final batch", i, w.Code)
				}
				full = append(full, time.Since(start).Microseconds())
			}
			if f.calls.Load() != 200 {
				t.Fatal(f.calls.Load())
			}
			if _, e := f.pool.Exec(ctx, `UPDATE search_exits SET state='offline',checked=now()`); e != nil {
				t.Fatal(e)
			}
			f.rt.Probe = func(context.Context) string { return "offline" }
			go f.rt.MonitorExit(ctx)
			// Respect the per-client quota even on loopback.
			resp := f.send("POST", "/search", "q="+term+"&request_id=benchlocal", "a", false)
			if resp.Code == 429 {
				t.Log("waiting for next rate window")
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-time.After(time.Until(time.Now().Truncate(time.Minute).Add(time.Minute)) + 200*time.Millisecond):
				}
				resp = f.send("POST", "/search", "q="+term+"&request_id=benchlocal", "a", false)
			}
			if resp.Code != 303 || !strings.Contains(resp.Header().Get("Location"), "view=") {
				t.Fatal("offline", resp.Code)
			}
			for range 100 {
				start := time.Now()
				w := f.send("GET", resp.Header().Get("Location"), "", "a", true)
				if w.Code != 200 || !strings.Contains(w.Body.String(), `data-scope="offline"`) || strings.Count(w.Body.String(), `class="res-card"`) < 3 {
					t.Fatal("local", w.Code)
				}
				local = append(local, time.Since(start).Microseconds())
			}
			if f.calls.Load() != 200 {
				t.Fatal("offline network")
			}
			for name, v := range map[string][]int64{"first": first, "final": full, "local": local} {
				sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
				t.Log(profile, name, "n", len(v), "p50/p95 us", v[49], v[94])
			}
		})
	}
}

func TestEngineStorageRecovery(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.unblock()
	runSQL := func(sql string) {
		if _, err := f.pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	runSQL(`CREATE FUNCTION fail_y() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.source_id='search-Y' THEN RAISE EXCEPTION 'fixture receipt failure'; END IF; RETURN NEW;END $$;
 CREATE TRIGGER fault BEFORE INSERT ON crawl_runs FOR EACH ROW EXECUTE FUNCTION fail_y()`)
	id := f.submit(t, "fault")
	runPending(t, f.rt, jobs.LaneInteractive)
	if count(t, f.pool, `select count(*) from search_tasks where id=$1 and status='queued' and finished_at is null and result_version=1 and requests=2`, id) != 1 {
		t.Fatal("unrecoverable partial batch")
	}
	f.check(t, id, "BC")
	if count(t, f.pool, "select count(*) from resources") != 3 {
		t.Fatal("failed receipt left resource")
	}
	runSQL(`ALTER TABLE crawl_runs DISABLE TRIGGER fault; UPDATE jobs SET run_after=now() WHERE kind='online_search'`)
	runPending(t, f.rt, jobs.LaneInteractive)
	// Y's retry returns no hits. Never reuse D from its rolled-back first try.
	f.check(t, id, "BC")
	if count(t, f.pool, `select count(*) from search_tasks where id=$1 and status='completed' and result_version=1 and requests=3 and new_links=1`, id) != 1 || f.calls.Load() != 3 || count(t, f.pool, "select count(*) from crawl_runs") != 2 {
		t.Fatal("retry invoked a completed source or lost counters")
	}
	runSQL(`CREATE FUNCTION fail_all() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'fixture loss';END $$;
 CREATE TRIGGER fault_all BEFORE INSERT ON crawl_runs FOR EACH ROW EXECUTE FUNCTION fail_all()`)
	id = f.submit(t, "failall")
	runPending(t, f.rt, jobs.LaneInteractive)
	runSQL(`UPDATE jobs SET run_after=now() WHERE kind='online_search'`)
	runPending(t, f.rt, jobs.LaneInteractive)
	if count(t, f.pool, `select count(*) from search_tasks where id=$1 and status='failed' and reason_code='storage' and requests=4 and finished_at is not null`, id) != 1 {
		t.Fatal("storage fault was reported as online success")
	}
	f.check(t, id, "")
}

// TestIsolatedSoak runs only fixture engines and explicit local jobs. No
// production scheduler, discovery seeds or paid services are started.
func TestIsolatedSoak(t *testing.T) {
	duration := 3 * time.Second
	if raw := os.Getenv("LR_SOAK"); raw != "" {
		d, e := time.ParseDuration(raw)
		if e != nil || d < time.Second || d > 25*time.Hour {
			t.Fatal("invalid LR_SOAK")
		}
		duration = d
	}
	f := setup(t)
	f.unblock()
	f.latency.Store(20)
	ctx := t.Context()
	start := time.Now()
	next := start
	for i := 1; ; i++ {
		ts := time.Now()
		if _, e := f.rt.Pipeline.Ingest(ctx, netsearch.Candidates("X", []netsearch.Hit{hit(fmt.Sprintf("soak%08d", i))})[0]); e != nil {
			t.Fatal(e)
		}
		id := f.submit(t, fmt.Sprintf("soak-%d", i))
		runPending(t, f.rt, jobs.LaneInteractive)
		f.check(t, id, "BCD")
		if f.calls.Load() != int32(i*2) {
			t.Fatal("unexpected traffic")
		}
		if i%720 == 0 {
			if _, _, e := jobs.Enqueue(ctx, f.pool, jobs.Spec{Lane: jobs.LaneMaintenance, Kind: "retention"}); e != nil {
				t.Fatal(e)
			}
			runPending(t, f.rt, jobs.LaneMaintenance)
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		var bytes, queued, retries, failed int64
		if e := f.pool.QueryRow(ctx, `SELECT pg_database_size(current_database()),count(*) FILTER(WHERE state IN ('running','queued')),count(*) FILTER(WHERE attempts>1),count(*) FILTER(WHERE state IN ('failed','dead')) FROM jobs`).Scan(&bytes, &queued, &retries, &failed); e != nil {
			t.Fatal(e)
		}
		stat := f.pool.Stat()
		t.Logf("sample=%d elapsed_ms=%d latency_ms=%d backlog=%d acquire_ms=%d empty_pool_acquires=%d heap_bytes=%d db_bytes=%d retries=%d failed=%d", i, time.Since(start).Milliseconds(), time.Since(ts).Milliseconds(), queued, stat.AcquireDuration().Milliseconds(), stat.EmptyAcquireCount(), m.HeapAlloc, bytes, retries, failed)
		if failed > 0 || time.Since(start) >= duration {
			if failed > 0 {
				t.Fatal("fixture job failure")
			}
			return
		}
		next = next.Add(5 * time.Second)
		if next.Before(time.Now()) {
			next = time.Now().Add(5 * time.Second)
		}
		if next.After(start.Add(duration)) {
			next = start.Add(duration)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Until(next)):
		}
	}
}

func TestScopeCannotOverrideOnline(t *testing.T) {
	f := setup(t)
	f.unblock()
	id := f.submit(t, "library")
	runPending(t, f.rt, jobs.LaneInteractive)
	f.check(t, id, "BCD")
	path := "/search?task=" + id + "&scope=library"
	w := f.send("GET", path, "", "a", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `data-scope="online"`) || strings.Count(w.Body.String(), `class="res-card"`) != 3 || strings.Contains(w.Body.String(), `aria-label="`+term+`"`) {
		t.Fatalf("scope override %d cards=%d %.300s", w.Code, strings.Count(w.Body.String(), `class="res-card"`), w.Body.String())
	}
	if w = f.send("GET", path, "", "b", false); w.Code == 200 {
		t.Fatal("another owner could access the task")
	}
	f.check(t, id+"?scope=library", "BCD")
	if f.calls.Load() != 2 {
		t.Fatal("view switch repeated network requests")
	}
}

func TestLanguageIntentIsolation(t *testing.T) {
	f := setup(t)
	f.unblock()
	submit := func(lang, who string) *httptest.ResponseRecorder {
		return f.send("POST", "/api/search/online", "q="+term+"&request_id=intent01&language="+lang, who, false)
	}
	a := submit("ja", "a")
	if a.Code != 202 || submit("ja", "a").Body.String() != a.Body.String() || submit("zh", "a").Code != 409 || submit("zh", "b").Code != 202 {
		t.Fatal("I12 language intent", a.Code, a.Body)
	}
	if count(t, f.pool, "SELECT count(distinct intent->>'language') FROM search_tasks") != 2 {
		t.Fatal("I12 snapshots")
	}
	runPending(t, f.rt, jobs.LaneInteractive)
	if count(t, f.pool, "SELECT count(distinct task_id) FROM search_evidence") != 2 {
		t.Fatal("I12 independent evidence")
	}
}

func TestI13Throttled(t *testing.T) {
	f := setup(t)
	f.rt.Engines = []netsearch.Engine{&fakeEngine{id: "X", err: &fetch.Error{Kind: fetch.KindRateLimited, Status: 429}}, &fakeEngine{id: "Y", hits: []netsearch.Hit{hit("Z")}}}
	id := f.submit(t, "throttled")
	runPending(t, f.rt, jobs.LaneInteractive)
	f.check(t, id, "Z")
	if count(t, f.pool, "SELECT count(*) FROM search_tasks WHERE id=$1 AND scope='online' AND status='partial' AND reason_code='rate_limited'", id) != 1 {
		t.Fatal("429 should not cause offline fallback")
	}
}

func TestI16VariantPages(t *testing.T) {
	f := setup(t)
	addEngineSource(t, f.pool, "archive")
	f.rt.Engines = []netsearch.Engine{&fakeEngine{id: "archive", hits: []netsearch.Hit{
		{Title: "machine learning dataset", PageURL: "https://public.example/test", Links: hit("M").Links},
		{Title: "机器学习 数据集", Links: hit("N").Links},
		{Title: "機械学習 データセット", Links: hit("O").Links},
	}}}
	w := f.send("POST", "/api/search/online", "q="+url.QueryEscape("機械学習 データセット")+"&request_id=test-variant", "a", false)
	var task struct {
		ID string `json:"task_id"`
	}
	if json.Unmarshal(w.Body.Bytes(), &task) != nil || task.ID == "" {
		t.Fatal(w.Code, w.Body)
	}
	runPending(t, f.rt, jobs.LaneInteractive)
	for _, path := range []string{"?per_page=2", "?per_page=2&page=2", "?per_page=2&sort=new", "?per_page=2&fixed=1&v=0"} {
		w = f.send("GET", "/api/search/tasks/"+task.ID+path, "", "a", false)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		if strings.Contains(path, "v=0") && strings.Contains(w.Body.String(), "cross_language") {
			t.Fatal("old version sees new evidence")
		}
		if path == "?per_page=2" && (!strings.Contains(w.Body.String(), `"cross_language":true`) || !strings.Contains(w.Body.String(), `"cross_language":false`)) {
			t.Fatal(w.Body)
		}
	}
	if count(t, f.pool, "SELECT count(DISTINCT variant) FROM search_evidence WHERE task_id=$1", task.ID) != 3 || count(t, f.pool, "SELECT count(*) FROM jobs WHERE kind='online_search'") != 1 {
		t.Fatal("variant evidence or pagination")
	}
}

func TestExplicitLocalSearchScopes(t *testing.T) {
	f := setup(t)
	_, err := f.rt.Pipeline.Ingest(t.Context(), ingest.Candidate{SourceID: "native-dht", ItemKey: "btih:" + strings.Repeat("a", 40), PageURL: "dht:" + strings.Repeat("a", 40), Title: term + " SwarmExample", Links: []ingest.CandidateLink{{URI: "magnet:?xt=urn:btih:" + strings.Repeat("a", 40) + "&dn=SwarmExample"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"dht", "library"} {
		r := f.send("POST", "/search", "scope="+scope+"&q="+term+"&request_id=localindex", "a", false)
		loc := r.Header().Get("Location")
		if r.Code != 303 || strings.Contains(loc, term) {
			t.Fatal(r.Code, loc)
		}
		for range 2 {
			page := f.send("GET", loc, "", "a", false)
			body := page.Body.String()
			if page.Code != 200 || !strings.Contains(body, `data-scope="`+scope+`"`) || !strings.Contains(body, "SwarmExample") || strings.Contains(body, term+" B") != (scope == "library") {
				t.Fatalf("bad local %s response %d %t %t", scope, page.Code, strings.Contains(body, "SwarmExample"), strings.Contains(body, term+" B"))
			}
		}
		if other := f.send("GET", loc, "", "b", false); other.Code != 410 {
			t.Fatal(other.Code)
		}
	}
	if count(t, f.pool, "SELECT count(*) FROM search_tasks") != 0 {
		t.Fatal("local search created task")
	}
}

func TestStatusBreakdownBrowser(t *testing.T) {
	if os.Getenv("LR_CORE_BROWSER") == "" {
		t.Skip("set LR_CORE_BROWSER with local playwright and Chrome")
	}
	f := setup(t)
	if _, err := f.pool.Exec(t.Context(), `WITH a AS (
       INSERT INTO resources(title,name_key,created_at) SELECT 'book '||i,'bk'||i,now()-i*interval '3 hours' FROM generate_series(0,71)i RETURNING id)
       INSERT INTO resource_languages(resource_id,codes) SELECT id,CASE WHEN id%3=0 THEN ARRAY['en','zh'] ELSE ARRAY['zh'] END FROM a`); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(f.h)
	defer srv.Close()
	out, err := exec.CommandContext(t.Context(), "node", "testdata/status.cjs", srv.URL).CombinedOutput()
	if err != nil {
		t.Fatal(string(out), err)
	}
	t.Log(string(out))
}

func TestMergedFormAndIdlePoll(t *testing.T) {
	f := setup(t)
	other := hit("Z")
	other.Title = "Unrelated publication"
	if _, err := f.rt.Pipeline.Ingest(t.Context(), netsearch.Candidates("X", []netsearch.Hit{other})[0]); err != nil {
		t.Fatal(err)
	}
	w := f.send("POST", "/search", "q="+term+"&scope=online&request_id=merged-fixture", "a", false)
	target := w.Header().Get("Location")
	if w.Code != 303 || !strings.Contains(target, "scope=online") || strings.Contains(target, "mix=") {
		t.Fatal(w.Code, target)
	}
	// Old mix bookmarks still display the union, including while queued.
	target = strings.Replace(target, "scope=online", "mix=1", 1)
	body := f.send("GET", target, "", "a", false).Body.String()
	if strings.Contains(body, "index-hits") || strings.Count(body, `class="rc-title"`) != 2 || strings.Index(body, `class="facets"`) > strings.Index(body, `class="rc-title"`) {
		t.Fatal("expected two local cards below facets")
	}
	facets, _, _ := strings.Cut(body, `id="results"`)
	if !strings.Contains(facets, "<small>2</small>") {
		t.Fatal("category counts should include only matching resources, once per resource")
	}
	filtered := f.send("GET", target+"&check=valid", "", "a", true)
	if filtered.Code != 200 || strings.Count(filtered.Body.String(), `class="rc-title"`) != 1 {
		t.Fatal("expected only the verified mirror's resource", filtered.Code)
	}
	r := httptest.NewRequest("GET", target, nil)
	r.AddCookie(&http.Cookie{Name: "lr-search", Value: strings.Repeat("a", 64)})
	r.Header.Set("X-LR-Partial", "1")
	r.Header.Set("X-LR-Status", "queued")
	r.Header.Set("X-LR-Version", "0")
	resp := httptest.NewRecorder()
	f.h.ServeHTTP(resp, r)
	if resp.Code != 204 || resp.Body.Len() != 0 {
		t.Fatal(resp.Code)
	}
	f.unblock()
	runPending(t, f.rt, jobs.LaneInteractive)
	resp = httptest.NewRecorder()
	f.h.ServeHTTP(resp, r)
	if resp.Code != 200 || strings.Count(resp.Body.String(), `class="rc-title"`) != 4 {
		t.Fatal("expected combined, deduplicated results", resp.Code)
	}
}

// A slow first receipt holds the task row. A second source must still be
// counted, even when its response arrives during that transaction.
func TestSlowReceiptDoesNotCancelOtherRoutes(t *testing.T) {
	f := setup(t)
	f.unblock()
	f.latency.Store(450)
	if _, err := f.pool.Exec(t.Context(), `CREATE FUNCTION slow_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN IF NEW.source_id='search-X' THEN PERFORM pg_sleep(3); END IF; RETURN NEW; END $$;
 CREATE TRIGGER delayed BEFORE INSERT ON crawl_runs FOR EACH ROW EXECUTE FUNCTION slow_receipt()`); err != nil {
		t.Fatal(err)
	}
	id := f.submit(t, "slow-receipt")
	runPending(t, f.rt, jobs.LaneInteractive)
	if count(t, f.pool, `SELECT count(*) FROM search_tasks WHERE id=$1 AND status='completed' AND result_version=2 AND requests=2`, id) != 1 ||
		count(t, f.pool, `SELECT sum(requests) FROM search_buckets`) != 2 ||
		count(t, f.pool, `SELECT sum(started) FROM search_buckets`) != 1 {
		t.Fatal("one slow source blocked the second source or its request accounting")
	}
	f.check(t, id, "BCD")
}
