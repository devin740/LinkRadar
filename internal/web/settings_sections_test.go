package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestAutomaticProgressCountsFirstInsertAndVerifiedSites(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	s := &Server{Pool: db}
	_, err := db.Exec(ctx, `INSERT INTO sites(host,url,status,auto_seed_at) VALUES
	 ('new.example','https://new.example/','ok',now()),
	 ('old.example','https://old.example/','ok',NULL);
	 UPDATE sites SET first_seen_at=now()-interval '2 days' WHERE host='old.example';
	 INSERT INTO directory_frontier(host,url,priority,origin,resource_lead,probed_at)
	 SELECT host,url,2,'origin',true,now() FROM sites;
	 INSERT INTO directory_frontier(host,url,priority,origin,resource_lead)
	 VALUES('waiting.example','https://waiting.example/',2,'origin',true);
	 INSERT INTO crawl_frontier(host,url,automatic) VALUES
	  ('new.example','https://new.example/a',true),
	  ('new.example','https://new.example/b',true),
	  ('old.example','https://old.example/manual',false);
	 INSERT INTO repo_discoveries(full_name,discovered_from) VALUES
	  ('one/project','new.example'),('another/project','elsewhere.example');
	 WITH r AS (INSERT INTO resources(title,name_key,status) VALUES ('Fixture','fixture','pending') RETURNING id),
	 links AS (INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,created_at)
	   SELECT r.id,'direct',k,'https://cdn.example/'||k,k,
	    CASE WHEN k='known' THEN now()-interval '1 day' ELSE now() END
	   FROM r CROSS JOIN (VALUES ('new'),('known'),('manual')) AS t(k) RETURNING id,identity)
	 INSERT INTO link_occurrences(link_id,source_id,page_url,raw_uri)
	  SELECT l.id,'web:'||f.host,f.url,l.identity FROM links l JOIN crawl_frontier f ON f.automatic=(l.identity<>'manual')`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.automaticProgress(ctx)
	want := automaticProgress{Checked: 2, Productive: 1, Pending: 2, Leads: 3, Indexed: 1, Links: 1, Projects: 1}
	if err != nil || *got != want {
		t.Fatalf("progress = %+v, want %+v, err = %v", got, want, err)
	}
}

func TestSettingsSaveCompatibility(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	s, err := New(db, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,config)
	 VALUES('github','github','github',true,'{}'), ('directory','directory','directory',true,'{}')
	 ON CONFLICT (id) DO UPDATE SET enabled=true`)
	if err != nil {
		t.Fatal(err)
	}
	post := func(values url.Values, inline bool, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/admin/collect", strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if inline {
			req.Header.Set("X-LinkRadar-Settings", "section")
		}
		w := httptest.NewRecorder()
		s.adminCollectUpdate(w, req)
		if w.Code != want {
			t.Fatalf("status %d, want %d (%s)", w.Code, want, w.Body.String())
		}
	}
	for _, tc := range []struct {
		form             url.Values
		noWeb, noRelease bool
	}{
		{url.Values{"no_web_repos": {"on"}}, true, false},
		{url.Values{"github_options": {"positive"}, "web_repos": {"on"}}, false, true},
		{url.Values{"github_options": {"positive"}}, true, true},
		{url.Values{"github_options": {"positive"}, "web_repos": {"on"}, "releases": {"on"}}, false, false},
	} {
		tc.form.Set("section", "github")
		tc.form.Set("enabled", "on")
		post(tc.form, true, http.StatusSeeOther)
		var noWeb, noRelease bool
		if err := db.QueryRow(ctx, `SELECT config->'no_web_repos',config->'no_release' FROM sources WHERE id='github'`).Scan(&noWeb, &noRelease); err != nil || noWeb != tc.noWeb || noRelease != tc.noRelease {
			t.Fatalf("got %v %v for %v, err %v", noWeb, noRelease, tc.form, err)
		}
	}
	bad := url.Values{"section": {"seeds"}, "seeds": {"file:///invalid"}}
	post(bad, true, http.StatusUnprocessableEntity)
	post(bad, false, http.StatusSeeOther)
	post(url.Values{"section": {"directory"}, "run_interval": {"90"}}, true, http.StatusSeeOther)
	byID, _, _ := s.loadCollectSources(httptest.NewRequest("GET", "/admin/collect", nil))
	if got := byID["directory"].IntervalSec; got != 90 {
		t.Errorf("got %d seconds, want 90", got)
	}
}

func TestSettingsSaveKeepsConcurrentChanges(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	st := s.Settings.Get(ctx)
	st.AutoPublish = true
	st.UILanguage = "zh-CN"
	if _, err := s.Settings.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	_ = s.Settings.Get(ctx) // warm the cache as it was before the other save
	_, err = db.Exec(ctx, `UPDATE settings SET value=value||'{"auto_publish":false,"ui_language":"ja","future_option":true,"ai_token":"changed"}'::jsonb WHERE key='app'`)
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"section=retention&reserve_mib=20480", "section=ai&ai_enabled=on"} {
		req := httptest.NewRequest("POST", "/admin/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.adminSettingsUpdate(w, req)
		if w.Code != http.StatusSeeOther {
			t.Fatalf("save: %d", w.Code)
		}
	}
	var ok bool
	err = db.QueryRow(ctx, `SELECT value @> '{"reserve_mib":20480,"auto_publish":false,"ui_language":"ja","future_option":true,"ai_enabled":true,"ai_token":"changed"}'::jsonb FROM settings WHERE key='app'`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("saving storage or AI overwrote other changes: %v", err)
	}
}

func TestSiteIntervalsKeepExactSeconds(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,interval_seconds) VALUES
	 ('native-dht','native_dht','Test DHT',false,20),('custom-feed','rss','Test Feed',true,90)
	 ON CONFLICT(id) DO UPDATE SET enabled=excluded.enabled,interval_seconds=excluded.interval_seconds`)
	if err != nil {
		t.Fatal(err)
	}
	post := func(data string, dht, feed int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/admin/collect", strings.NewReader("section=sites&enabled_custom-feed=on&"+data))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.adminCollectUpdate(w, req)
		var ok bool
		err := db.QueryRow(ctx, `SELECT (SELECT NOT enabled AND interval_seconds=$1 FROM sources WHERE id='native-dht')
		 AND (SELECT enabled AND interval_seconds=$2 FROM sources WHERE id='custom-feed')`, dht, feed).Scan(&ok)
		if err != nil || !ok || w.Code != 303 {
			t.Fatalf("intervals after %s, got %d, %v", data, w.Code, err)
		}
	}
	post("interval_native-dht=1&interval_custom-feed=1", 20, 90)
	post("seconds_native-dht=60&seconds_custom-feed=75", 60, 75)
	post("seconds_native-dht=20&seconds_custom-feed=75", 20, 75)
	post("interval_custom-feed=10", 20, 600)
}
