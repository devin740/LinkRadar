package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestPublicDiscoveryAndRecovery(t *testing.T) {
	ctx, pool := t.Context(), testdb.New(t)
	s, err := New(pool, &config.Config{HideAdult: true})
	if err != nil {
		t.Fatal(err)
	}
	st := s.Settings.Get(ctx)
	st.OnlineSearchEnabled = true
	if _, err = s.Settings.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO sites(host,url,title,description,status,tags,resource_pages,resource_links) VALUES
 ('course.example','https://course.example/','Learn','首页 | 登录 | Copy and learn with sample projects','ok','{AI,ai,AI}',2,4),
 ('other.example','https://other.example/','Other','���','ok','{ai,news}',0,0);
 INSERT INTO resources(title,category,origin_source,origin_key,search_tsv) VALUES
 ('Blender handbook','book','web:course.example','one',to_tsvector('simple','blender handbook')),
 ('Blender studio','software','web:course.example','two',to_tsvector('simple','blender studio'));
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 SELECT id,'direct',id::text,'https://example.org/file','https://example.org/file','valid' FROM resources;`)
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	var cookies []*http.Cookie
	send := func(path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "lr-lang", Value: "zh-CN"})
		for _, c := range cookies {
			req.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%.75s => %d, expected %d %.100s", path, w.Code, status, w.Body.String())
		}
		cookies = append(cookies, w.Result().Cookies()...)
		return w
	}
	check := func(body string, expected ...string) {
		t.Helper()
		for _, needle := range expected {
			if !strings.Contains(body, needle) {
				t.Fatalf("missing %q", needle)
			}
		}
	}
	home := send("/", "", 200).Body.String()
	check(home, `class="home-hero"`, `value="online" disabled`, `aria-pressed=`, `id="home-overview"`, `class="console-mini"`, `id="home-charts"`)
	refresh := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	refresh.Header.Set("X-LR-Partial", "home")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, refresh)
	check(rr.Body.String(), `"home-stats":`, `"home-graphs":`, `stat-bar`, `table-view`)
	if strings.Contains(send("/api/status", "", 200).Body.String(), "home-graphs") {
		t.Fatal("regular status refresh includes HTML")
	}
	if strings.Contains(home, `data-add-site`) {
		t.Fatal("visitor home should not expose admin actions")
	}
	code := send("/code?cat=ai-context&lang=Go", "", 200).Body.String()
	_, form, ok := strings.Cut(code, `id="quick-search"`)
	form, _, _ = strings.Cut(form, "</form>")
	if !ok || strings.Contains(form, `name="cat"`) || strings.Contains(form, `name="lang"`) {
		t.Fatal("global search inherited project filters")
	}
	fail := send("/search", "q=Blender&scope=round", 503)
	check(fail.Body.String(), `value="Blender"`, `name="scope" value="library"`, `role="alert"`)
	if !strings.HasPrefix(fail.Header().Get("Content-Type"), "text/html") {
		t.Fatal("wrong error media type")
	}
	api := send("/api/search/online", "q=Blender&scope=online", 503)
	if !strings.HasPrefix(api.Header().Get("Content-Type"), "application/json") {
		t.Fatal("API contract")
	}
	follow := func(body string) string {
		t.Helper()
		loc := send("/search", body, 303).Header().Get("Location")
		if !strings.HasPrefix(loc, "/search?") || strings.Contains(strings.ToLower(loc), "blender") {
			t.Fatal("expected private local search redirect")
		}
		return send(loc, "", 200).Body.String()
	}
	results := follow("q=Blender&scope=library")
	check(results, `class="result-tabs"`, `class="result-filters"`, `Blender handbook`, `Blender studio`, `href="/apps?q=Blender"`)
	narrowed := follow("q=studio&within=Blender&scope=library&cat=software")
	check(narrowed, `value="Blender studio"`, `class="applied-filters"`, `Blender studio`)
	if strings.Contains(narrowed, "Blender handbook") {
		t.Fatal("refinement did not narrow matches")
	}
	check(follow("q=Blender&scope=library&cat=game"), "当前筛选下没有结果", "共 2 个资源")
	check(send("/apps?q=Blender", "", 200).Body.String(), "软件资源 · 1", "全部资源 · 2")
	const ref = "https://dl.flathub.org/repo/appstream/org.blender.Blender.flatpakref"
	if _, err := pool.Exec(ctx, `UPDATE resource_links SET canonical_url=$1,raw_uri=$1 WHERE resource_id=2`, ref); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE resources SET meta='{"files":[{"path":"org.blender.Blender.flatpakref"}]}' WHERE id=2`); err != nil {
		t.Fatal(err)
	}
	detail := send("/r/2", "", 200).Body.String()
	check(detail, `href="https://flathub.org/apps/org.blender.Blender"`, "查看安装方式 · Flathub", "下载 .flatpakref", `href="`+ref+`"`, `<td>org.blender.Blender.flatpakref</td>`)
	if strings.Contains(detail, `<th class="num">大小</th>`) {
		t.Fatal("empty file size column")
	}
	if _, err := pool.Exec(ctx, `UPDATE resources SET meta='{"files":[{"path":"file","size":4096},{"path":"info"}]}' WHERE id=2`); err != nil {
		t.Fatal(err)
	}
	check(send("/r/2", "", 200).Body.String(), `<th class="num">大小</th>`, `<td>info</td><td class="num">—</td>`)
	tags := s.scopedSiteTags(ctx, SiteFilter{Resource: true, Public: true}, 10)
	if len(tags) != 1 || tags[0].Value != "ai" || tags[0].Count != 1 {
		t.Fatalf("unscoped tags: %#v", tags)
	}
	sites := send("/sites?resource=1&tag=AI", "", 200).Body.String()
	check(sites, "Copy and learn with sample projects", "#ai")
	if strings.Contains(sites, "首页 | 登录") || strings.Contains(sites, "#news") {
		t.Fatal("navigation text or unrelated tag leaked")
	}
	check(send("/sites?resource=1&tag=news", "", 200).Body.String(), "当前筛选下没有结果")
	check(send("/sites/1?check=valid", "", 200).Body.String(), "发现资源链接 4 条", "有效 · 2", "Blender handbook")
	send("/r/1/feedback", "reason="+url.QueryEscape("other text"), 400)
	send("/r/1/feedback", "reason=category", 303)
	check(send("/personal/titles", "id=1&id=2", 200).Body.String(), "Blender handbook", "Blender studio")
	if _, err = pool.Exec(ctx, "UPDATE resources SET status='hidden' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(send("/personal/titles", "id=1", 200).Body.String(), "handbook") {
		t.Fatal("stale hidden bookmark")
	}
	var n int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE kind='resource_feedback' AND data->>'resource_id'='1'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("invalid report %v %v", n, err)
	}
}

func TestBackupRunningRenders(t *testing.T) {
	pool := testdb.New(t)
	s, err := New(pool, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	s.bk.running = true
	s.bk.started = time.Now()
	req := httptest.NewRequest("GET", "/admin/backups", nil)
	req = req.WithContext(context.WithValue(req.Context(), adminKey{}, &adminCtx{UserID: 1, Username: "review", CSRF: "fixture"}))
	rec := httptest.NewRecorder()
	s.adminBackups(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "data-backup-running") {
		t.Fatalf("running backup page failed %d %.120s", rec.Code, rec.Body.String())
	}
}

func TestResourceActions(t *testing.T) {
	for _, raw := range []string{"https://dl.flathub.org.invalid/repo/appstream/org.test.App.flatpakref", "https://dl.flathub.org/repo/appstream/../org.test.App.flatpakref", "https://dl.flathub.org/repo/appstream/org.test.App.flatpakref?extra=1"} {
		if (LinkView{Provider: "direct", URL: raw}).FlathubPage() != "" {
			t.Fatalf("wrong Flathub reference %q", raw)
		}
	}
	doi := LinkView{Provider: "doi", URL: "https://doi.org/10.1234/sample"}
	if doi.DOI() != "10.1234/sample" || doi.Action("paper") != "查看论文原文" {
		t.Fatal("DOI must be attributable")
	}
	if (LinkView{Provider: "direct", URL: "https://flathub.org/apps/example"}).Action("software") != "查看安装方式" {
		t.Fatal("installer")
	}
	if (LinkView{Provider: "quark", URL: "https://pan.quark.cn/s/example"}).Action("paper") != "打开分享页" {
		t.Fatal("cloud share mislabeled")
	}
	if (ResourceView{Category: "programming", ParentCategory: "course"}).ActionCategory() != "course" {
		t.Fatal("missing course family")
	}
	if siteDescription("首页 | 登录 | 注册 | ���") != "" {
		t.Fatal("navigation noise")
	}
}
