package acceptance

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/db"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/seed"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/devin740/LinkRadar/internal/web"
	"github.com/devin740/LinkRadar/internal/worker"
)

func TestVisitorForms(t *testing.T) {
	if os.Getenv("LR_CORE_BROWSER") == "" {
		t.Skip("set LR_CORE_BROWSER with Playwright and Chrome")
	}
	f := setup(t)
	if _, err := seed.Sources(t.Context(), f.pool); err != nil {
		t.Fatal(err)
	}
	if err := web.SetAdminPassword(t.Context(), f.pool, "admin", "visitor-fixture", false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO worker_heartbeats(worker_id,role,version,started_at,seen_at,info) VALUES ('sample','worker','fixture',now(),now(),'{"sys":{"disk_total":1099511627776,"disk_free":536870912000}}');
 INSERT INTO resources(title,category,origin_source,search_tsv,meta)
 SELECT title,category,'demo',to_tsvector('simple',title),'{"title_language":"en"}' FROM (VALUES
 ('Orbit Atlas 2.1 Linux x64','software'),('Treasure Island (Robert Louis Stevenson, 1883) Chapter 2','book'),
 ('Treasure Island (Robert Louis Stevenson, 1883) Chapter 1','book'),
 ('Open Field Guide · 夜空観察ノート','book'),
 ('星图手册 · 入门篇','book')) t(title,category);
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 SELECT id,'direct','sample'||id,'https://demo.invalid/'||id,'https://demo.invalid/'||id,'valid' FROM resources WHERE origin_source='demo'`); err != nil {
		t.Fatal(err)
	}
	const title = "Orbit Atlas 2.1 Linux x64"
	if _, err := f.pool.Exec(t.Context(), "update resources set search_tsv=array_to_tsvector($1::text[]) where title=$2", textsearch.DocTokens(title), title); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO sites(host,url,title,status,search_tsv)
 SELECT host,'https://'||host,'Orbit Atlas',state,array_to_tsvector($1::text[]) FROM (VALUES ('atlas.example','ok'),('private.example','hidden')) s(host,state)`, textsearch.DocTokens(title)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO repos(id,full_name,is_fork,search_tsv) VALUES (991011,'orbit/atlas',false,array_to_tsvector($1::text[])),(991012,'orbit/fork',true,array_to_tsvector($1::text[]))`, textsearch.DocTokens(title)); err != nil {
		t.Fatal(err)
	}
	// Start with a warm, initialized library, including a healthy synthetic heartbeat.
	s, err := web.New(f.pool, testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	f.h = s.Handler()
	f.latency.Store(1)
	f.rt.Engines[1] = &fakeEngine{id: "Y", err: context.DeadlineExceeded, delay: 100 * time.Millisecond, hits: nil}

	srv := httptest.NewServer(f.h)
	defer srv.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			runPending(t, f.rt, jobs.LaneInteractive)
			time.Sleep(45 * time.Millisecond)
		}
	}()
	// Isolated low-disk fixture with a low-disk heartbeat.
	// Do not alter either production code or the real filesystem to simulate pressure.
	limited := setup(t)
	if _, err := limited.pool.Exec(ctx, `INSERT INTO worker_heartbeats(worker_id,role,version,started_at,seen_at,info) VALUES ('sample','worker','fixture',now(),now(),'{"disk_paused":true,"sys":{"disk_total":1099511627776,"disk_free":5368709120}}')`); err != nil {
		cancel()
		<-done
		t.Fatal(err)
	}
	pressureServer, err := web.New(limited.pool, testConfig(t))
	if err != nil {
		cancel()
		<-done
		t.Fatal(err)
	}
	low := httptest.NewServer(pressureServer.Handler())
	defer low.Close()
	freshCfg := testConfig(t)
	freshCfg.SetupToken = "isolated-install-fixture-00001"
	freshCfg.BootstrapPasswd = ""
	fresh, err := web.New(testdb.New(t), freshCfg)
	if err != nil {
		cancel()
		<-done
		t.Fatal(err)
	}
	install := httptest.NewServer(fresh.Handler())
	defer install.Close()
	out, err := exec.CommandContext(ctx, "node", "testdata/visitor.cjs", srv.URL, low.URL, install.URL).CombinedOutput()
	cancel()
	<-done
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
}

func TestDemoIsolation(t *testing.T) {
	ctx := t.Context()
	real := setup(t)
	if _, err := db.MigrateMode(ctx, real.pool, true); err == nil || count(t, real.pool, "SELECT count(*) FROM resources") != 2 {
		t.Fatal("claimed populated database")
	}
	pool := testdb.Empty(t)
	for range 2 {
		if _, err := db.MigrateMode(ctx, pool, true); err != nil {
			t.Fatal(err)
		}
		if err := db.SeedDemo(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Migrate(ctx, pool); err == nil {
		t.Fatal("normal migration allowed on demo")
	}
	cfg := testConfig(t)
	cfg.DemoMode = true
	s, err := web.New(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{pool: pool, h: s.Handler()}
	for _, path := range []string{"/admin", "/status", "/api/status", "/api/activity", "/api/v1/search", "/api/v1/resources/1", "/api/search/online", "/api/federation/v1/export", "/api/federation/v1/push", "/mcp", "/feed.xml", "/sitemap.xml", "/icon/site/1", "/setup", "/unknown"} {
		for _, method := range []string{"GET", "POST"} {
			w := f.send(method, path, "q=Orbit", "a", false)
			if w.Code != 404 || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
				t.Fatal(method, path, w.Code)
			}
		}
	}
	for _, path := range []string{"/", "/c/software", "/r/1"} {
		w := f.send("GET", path, "", "a", false)
		if w.Code != 200 || strings.Contains(w.Body.String(), "pan.quark.cn") {
			t.Fatal(path, w.Code)
		}
	}
	w := f.send("POST", "/search", "q=Orbit&scope=online", "a", false)
	if w.Code != 303 {
		t.Fatal(w.Code)
	}
	page := f.send("GET", w.Header().Get("Location"), "", "a", false)
	if !strings.Contains(page.Body.String(), "Orbit Atlas") {
		t.Fatal("sample not shown", page.Code)
	}
	var appID string
	if err := pool.QueryRow(ctx, "select id::text from resources where origin_key='atlas1'").Scan(&appID); err != nil {
		t.Fatal(err)
	}
	detail := f.send("GET", "/r/"+appID, "", "a", false)
	if detail.Code != 200 || !strings.Contains(detail.Body.String(), "Orbit Atlas v2.0") {
		t.Fatal("missing sample version")
	}
	rt := worker.New(pool, cfg)
	rt.Engines = real.rt.Engines
	short, stop := context.WithTimeout(ctx, 120*time.Millisecond)
	defer stop()
	if err := rt.Run(short); err != nil {
		t.Fatal(err)
	}
	if real.calls.Load() != 0 || count(t, pool, "SELECT count(*) FROM resources") != 5 || count(t, pool, "SELECT count(*) FROM jobs") != 0 || count(t, pool, "SELECT count(*) FROM search_tasks") != 0 {
		t.Fatal("demo performed real work")
	}
}

func TestPublicStatusOff(t *testing.T) {
	f := setup(t)
	s, err := web.New(f.pool, testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	v := s.Settings.Get(t.Context())
	v.PublicStatus = false
	if _, err = s.Settings.Save(t.Context(), v); err != nil {
		t.Fatal(err)
	}
	f.h = s.Handler()
	for _, partial := range []bool{true, false} {
		for _, path := range []string{"/", "/status", "/api/status", "/api/activity", "/sitemap.xml"} {
			w := f.send("GET", path, "", "a", partial)
			if path == "/" || path == "/sitemap.xml" {
				if w.Code != 200 {
					t.Fatal(path, w.Code)
				}
				for _, needle := range []string{"/status", "data-activity", "home-overview", "data-live-status", "home-charts"} {
					if strings.Contains(w.Body.String(), needle) {
						t.Fatal(path, needle)
					}
				}
			} else if w.Code != 404 || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
				t.Fatal(path, w.Code)
			}
		}
	}
}

func TestAnonymousAccessMatrix(t *testing.T) {
	f := setup(t)
	cfg := testConfig(t)
	for _, private := range []bool{false, true} {
		cfg.PrivateMode = private
		s, err := web.New(f.pool, cfg)
		if err != nil {
			t.Fatal(err)
		}
		handler := s.Handler()
		for _, path := range []string{"/", "/c/software", "/r/1", "/search?page=2", "/status", "/api/activity", "/api/status", "/feed.xml", "/sitemap.xml", "/api/v1/search", "/mcp", "/api/federation/v1/export", "/healthz", "/readyz", "/static/app.js", "/admin/settings", "/admin/backups", "/admin/jobs", "/admin/saved-searches"} {
			for _, html := range []bool{true, false} {
				r := httptest.NewRequest("GET", path, nil)
				if html {
					r.Header.Set("Accept", "text/html")
				} else {
					r.Header.Set("Accept", "application/json")
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				if strings.HasPrefix(path, "/static") || path == "/healthz" || path == "/readyz" {
					if w.Code != 200 {
						t.Errorf("%s %d", path, w.Code)
					}
					continue
				}
				admin := strings.HasPrefix(path, "/admin")
				if private {
					want := http.StatusUnauthorized
					if html || admin {
						want = 303
					}
					if w.Code != want || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
						t.Errorf("private %s %d", path, w.Code)
					}
				} else if admin || strings.HasPrefix(path, "/api/federation") || path == "/mcp" {
					if w.Code == 200 {
						t.Errorf("unexpected access to %s", path)
					}
				} else if w.Code != 200 {
					t.Errorf("guest %s %d", path, w.Code)
				}
			}
		}
	}
}

func TestReadTokenAndVisibility(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	s, err := web.New(f.pool, testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	v := s.Settings.Get(ctx)
	v.AIToken = "fixture-read-only"
	v.HideAdult = true
	if _, err = s.Settings.Save(ctx, v); err != nil {
		t.Fatal(err)
	}
	if _, err = f.pool.Exec(ctx, `INSERT INTO resources(title,status,category) VALUES('HiddenFixture','hidden','book'),('FilteredFixture','published','adult')`); err != nil {
		t.Fatal(err)
	}
	f.h = s.Handler()
	for _, path := range []string{"/", "/search?sort=new", "/feed.xml", "/api/activity", "/c/book"} {
		w := f.send("GET", path, "", "a", false)
		if w.Code != 200 || strings.Contains(w.Body.String(), "HiddenFixture") || strings.Contains(w.Body.String(), "FilteredFixture") {
			t.Fatal(path, w.Code)
		}
	}
	for _, path := range []string{"/api/v1/search", "/mcp", "/api/federation/v1/export"} {
		for _, authorized := range []bool{false, true} {
			method := "GET"
			if path == "/mcp" {
				method = "POST"
			}
			r := httptest.NewRequest(method, path, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
			r.Header.Set("Content-Type", "application/json")
			if authorized {
				r.Header.Set("Authorization", "Bearer "+v.AIToken)
			}
			w := httptest.NewRecorder()
			f.h.ServeHTTP(w, r)
			if authorized && path != "/api/federation/v1/export" {
				if w.Code != 200 {
					t.Errorf("%s %d", path, w.Code)
				}
			} else if w.Code == 200 {
				t.Errorf("%s token isolation", path)
			}
		}
	}
}
