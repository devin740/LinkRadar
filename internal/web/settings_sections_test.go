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
