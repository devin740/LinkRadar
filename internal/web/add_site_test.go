package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestSeedAppendDoesNotClobberOrResume(t *testing.T) {
	pool := testdb.New(t)
	s := &Server{Pool: pool}
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,config) VALUES ('webcrawl','webcrawl','test',false,'{"no_extract":true}')`)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"http://localhost/", "http://127.0.0.1/", "https://site.test:9000/", "https://name:pass@site.test/", "file:///folder"} {
		if _, err := parseSeeds(v); err == nil {
			t.Fatal("unexpected seed", v)
		}
	}
	req := httptest.NewRequest("POST", "/admin/add-site", nil)
	in, err := parseSeeds("Docs.Example.org/help")
	if err != nil || len(in) != 1 {
		t.Fatal(in, err)
	}
	for _, expected := range []int{1, 0} {
		if ok, err := s.saveSeeds(req, in, true); ok != expected || err != nil {
			t.Fatal(ok, err)
		}
	}
	req.PostForm = url.Values{"revision": {seedRevision(nil)}}
	if _, err := s.saveSeeds(req, []string{}, false); !errors.Is(err, errStaleSeeds) {
		t.Fatal(err)
	}
	var good bool
	if err := pool.QueryRow(ctx, `SELECT NOT enabled AND config->>'no_extract'='true' AND config->'seeds'='["https://docs.example.org/help"]'::jsonb FROM sources WHERE id='webcrawl'`).Scan(&good); err != nil || !good {
		t.Fatal(good, err)
	}
	if _, err := parseSeeds(strings.Repeat("a", 2100) + ".net"); err == nil {
		t.Fatal("oversized seed")
	}
}

func TestSeedBatchValidation(t *testing.T) {
	seeds, err := parseSeeds(" Docs.example.org/a \r\n\nhttps://docs.example.org/a\nother.example.org/b")
	if err != nil || len(seeds) != 2 || seeds[1] != "https://other.example.org/b" {
		t.Fatal(seeds, err)
	}
	for _, bad := range []string{"example.org other.org", "one.org,https://two.org", "http://127.0.0.1"} {
		seeds, err = parseSeeds("valid.example.org\r\n\r\n" + bad)
		if len(seeds) != 0 || !errors.Is(err, invalidSeed(3)) {
			t.Fatal(seeds, err)
		}
	}
}

func TestSharedBuiltinSwitchDoesNotResumePausedTasks(t *testing.T) {
	pool := testdb.New(t)
	s := &Server{Pool: pool}
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,config) VALUES ('webcrawl','webcrawl','test',false,'{}'),('directory','directory','dir',true,'{}')`)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/admin/collect", nil)
	r.PostForm = url.Values{"revision": {seedRevision(nil)}, "builtin_revision": {builtinRevision(false, false)}}
	if _, err := s.saveSeeds(r, nil, false); err != nil {
		t.Fatal(err)
	}
	var good bool
	if err := pool.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(enabled=(id='directory')) FROM sources WHERE id IN ('webcrawl','directory') AND config->>'no_builtin_seeds'='true'`).Scan(&good); err != nil || !good {
		t.Fatal(err, good)
	}
	r.PostForm.Set("builtin_mode", "on")
	if _, err := s.saveSeeds(r, nil, false); !errors.Is(err, errStaleSeeds) {
		t.Fatal(err)
	}
	r.PostForm.Set("builtin_revision", builtinRevision(true, true))
	if _, err := s.saveSeeds(r, []string{"https://example.org/"}, false); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*)=2 FROM sources WHERE id IN ('webcrawl','directory') AND config->>'no_builtin_seeds'='false'`).Scan(&good); err != nil || !good {
		t.Fatal(err, good)
	}
}

func TestAddSiteReceipt(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	s, err := New(db, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	st := s.st(ctx)
	st.PublicStatus = false
	st.CollectionPaused = false
	if _, err = s.Settings.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	session := strings.Repeat("q", 64)
	exec(`WITH a AS (INSERT INTO admin_users(username,password_hash) VALUES ('actor','fixture') RETURNING id)
 INSERT INTO sessions(token_hash,user_id,csrf_token,expires_at) SELECT $1,id,'response-token',now()+interval '1h' FROM a`, hashToken(session))
	exec(`INSERT INTO sources(id,kind,name,enabled,config) VALUES
 ('webcrawl','webcrawl','fixture',true,'{"seeds":["https://old.example.org/"]}'),
 ('directory','directory','directory',true,'{}') ON CONFLICT(id) DO UPDATE SET enabled=true,config=excluded.config`)
	h := s.Handler()
	request := func(method, path, raw string, admin bool) *httptest.ResponseRecorder {
		t.Helper()
		form := url.Values{"url": {raw}, "csrf": {"response-token"}}
		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		if admin {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		}
		r.AddCookie(&http.Cookie{Name: "lr-lang", Value: "zh-CN"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	post := func(raw string) *url.URL {
		t.Helper()
		w := request(http.MethodPost, "/admin/add-site", raw, true)
		location := w.Header().Get("Location")
		u, err := url.Parse(location)
		if err != nil || w.Code != 303 || u.Path != "/admin/add-site" || u.Fragment != "" || u.Query().Get("batch") == "" || strings.Contains(location, "private-path") {
			t.Fatalf("unexpected receipt: %d %s %v", w.Code, location, err)
		}
		return u
	}
	get := func(path string, want ...string) string {
		t.Helper()
		w := request(http.MethodGet, path, "", true)
		body := w.Body.String()
		if w.Code != 200 || strings.Contains(body, "private-path") || strings.Contains(body, "other.example.org") || strings.Contains(body, "old.example.org") || strings.Contains(body, " autofocus") {
			t.Fatalf("invalid response or leaked another submission: %d, %.180s", w.Code, body)
		}
		for _, needle := range want {
			if !strings.Contains(body, needle) {
				t.Fatalf("receipt missing %q: %d %.200s", needle, w.Code, body)
			}
		}
		return body
	}
	const seed = "docs.example.org/private-path"
	u := post(seed + "\nold.example.org\n" + seed)
	post("other.example.org")
	get(u.String(), "已添加 1 个网址，跳过 2 个重复项", "docs.example.org", "排队中", "尚未抓取", "等待后台调度", "/admin/jobs?kind=discover", "/admin/sites?q=example.org", "data-batch=")
	poll := "/admin/seed-progress?batch=" + u.Query().Get("batch")
	if w := request(http.MethodGet, poll, "", false); w.Code == http.StatusOK {
		t.Fatal("private progress visible without an admin session")
	}
	exec(`UPDATE sources SET next_run_at=now()+interval '12 minutes' WHERE id='webcrawl'`)
	get(poll, "排队中", "下次运行")
	st.CollectionPaused = true
	if _, err = s.Settings.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	sources := request(http.MethodGet, "/admin/sources?origin=custom", "", true)
	if sources.Code != 200 || !strings.Contains(sources.Body.String(), "采集已暂停") || !strings.Contains(sources.Body.String(), "网址库显示网站本身") {
		t.Fatalf("source visibility: %d %.250s", sources.Code, sources.Body.String())
	}
	if strings.Contains(get(poll, "采集已暂停", "/admin/settings#collection"), "下次运行") {
		t.Fatal("paused collection must not promise a run time")
	}
	st.CollectionPaused = false
	if _, err = s.Settings.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE sources SET enabled=false WHERE id='webcrawl'`)
	get(poll, "资源采集已停用", "/admin/collect#crawler")
	exec(`UPDATE sources SET enabled=true WHERE id='webcrawl';
 UPDATE crawl_frontier SET next_at=now()+interval '3h',error='Get private-path: context deadline exceeded',http_status=504 WHERE url LIKE '%private-path'`)
	get(poll, "排队中", "下次运行", "访问超时", "HTTP 504")
	exec(`UPDATE crawl_frontier SET state='failed',fetched_at=now(),http_status=404,error='HTTP 404: private-path' WHERE url LIKE '%private-path'`)
	get(poll, "访问失败", "HTTP 404")
	exec(`UPDATE crawl_frontier SET state='done',http_status=200,error='' WHERE url LIKE '%private-path'`)
	if strings.Contains(get(poll, "未发现资源链接"), "尚未抓取") {
		t.Fatal("completed page shown as unfetched")
	}
	get(post(seed).String(), "已添加 0 个网址，跳过 1 个重复项", "未发现资源链接")
	exec(`UPDATE sources SET config='{"seeds":["https://old.example.org/","https://other.example.org/"]}' WHERE id='webcrawl'`)
	get(poll, "网站列表已更改")
}

func TestAddSiteReceiptPagination(t *testing.T) {
	all := []string{"https://previous.example.org"}
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m"} {
		all = append(all, "https://"+name+".example.org")
	}
	batch := seedBatch(all, all[1:])
	submitted, err := batchSeeds(append(all, "https://later.example.org"), batch)
	if err != nil || len(submitted) != 13 {
		t.Fatal(submitted, err)
	}
	panel := seedPanel{Recent: true, Batch: batch, Page: 3}
	seedHosts(&panel, crawler.Config{Seeds: submitted})
	panel.paginate()
	if panel.Total != 13 || panel.Pages != 3 || panel.Prev != 2 || panel.Next != 0 || len(panel.Rows) != 1 || panel.Rows[0].Host != "a.example.org" {
		t.Fatalf("lost batch pagination: %+v", panel)
	}
	for _, bad := range []string{"", "bad", ".1234", strings.Repeat("a", 3000) + ".1234", batch + "x"} {
		if _, err := batchSeeds(all, bad); !errors.Is(err, errStaleSeeds) {
			t.Fatal("accepted invalid batch", bad)
		}
	}
}
