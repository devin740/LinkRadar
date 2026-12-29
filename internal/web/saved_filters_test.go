package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

func TestSavedSearchFromResultsAndEditor(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	s, err := New(db, &config.Config{AutoPublish: true, HideAdult: true, LocalSearchPerMinute: 100})
	if err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	admin := strings.Repeat("alice", 10)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO admin_users(username,password_hash) VALUES ('alice','unused')")
	exec("INSERT INTO sessions(token_hash,user_id,csrf_token,expires_at) VALUES ($1,1,'fixture',now()+interval '1 hour')", hashToken(admin))
	exec(`INSERT INTO resources(title,category,origin_source,search_tsv,tags)
 SELECT '机器学习 '||n,cat,origin,array_to_tsvector($1::text[]),ARRAY['人工智能','研究生']
 FROM (VALUES (1,'paper','web:fixture.test'), (2,'report','web:fixture.test'), (3,'paper','web:other.test')) x(n,cat,origin)`, textsearch.DocTokens("机器学习"))
	exec(`INSERT INTO resource_languages(resource_id,codes) SELECT id,ARRAY['zh'] FROM resources;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri)
 SELECT id,'quark',id::text,'fixture','fixture' FROM resources`)
	send := func(path string, data url.Values, signedIn bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		method := http.MethodGet
		if data != nil {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, path, strings.NewReader(data.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "lr-lang", Value: "zh-CN"})
		req.AddCookie(&http.Cookie{Name: "lr-search", Value: strings.Repeat("s", 64)})
		if signedIn {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: admin})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: status %d, want %d: %.240s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	parse := func(w *httptest.ResponseRecorder) *goquery.Document {
		t.Helper()
		doc, err := goquery.NewDocumentFromReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	hidden := func(form *goquery.Selection) url.Values {
		t.Helper()
		if form.Length() != 1 {
			t.Fatalf("expected one form, found %d", form.Length())
		}
		values := url.Values{}
		form.Find("input[type=hidden]").Each(func(_ int, field *goquery.Selection) {
			values.Add(field.AttrOr("name", ""), field.AttrOr("value", ""))
		})
		return values
	}
	choices := map[string]string{"cat": "paper", "origin": "web:fixture.test", "resource_lang": "zh", "provider": "quark", "check": "unchecked", "level": "研究生"}
	editor := parse(send("/admin/saved", nil, true, 200))
	for key, value := range choices {
		if editor.Find(`select[name="`+key+`"] option[value="`+value+`"]`).Length() != 1 {
			t.Fatalf("missing %s option %s", key, value)
		}
	}
	form := url.Values{"csrf": {"fixture"}, "action": {"preview"}, "q": {"机器学习"}, "cat": {"论文"}, "provider": {"夸克网盘"},
		"check": {"未检查"}, "resource_lang": {"中文"}, "origin": {"web:fixture.test"}, "level": {"研究生"}, "genre": {"人工智能"}, "days": {"7"}}
	preview := parse(send("/admin/saved", form, true, 200))
	if !strings.Contains(preview.Find("[data-saved-preview]").Text(), "共 1 个资源") {
		t.Fatal("wrong preview for Chinese labels")
	}
	for key, value := range choices {
		if preview.Find(`select[name="`+key+`"] option[selected]`).AttrOr("value", "") != value {
			t.Fatalf("preview lost %s", key)
		}
	}
	form.Set("origin", "web:other.test")
	form.Set("cat", "report")
	zero := parse(send("/admin/saved", form, true, 200))
	if !strings.Contains(zero.Find("[data-saved-preview]").Text(), "共 0 个资源") {
		t.Fatal("zero matches must be distinguished from no preview")
	}
	var n int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM saved_searches").Scan(&n); err != nil || n != 0 {
		t.Fatal("preview wrote subscriptions", n, err)
	}

	params := url.Values{"scope": {"library"}, "q": {"机器学习"}, "days": {"7"}, "genre": {"人工智能"}}
	for key, value := range choices {
		params.Set(key, value)
	}
	results := func(filters url.Values, signedIn bool) *goquery.Document {
		t.Helper()
		redirect := send("/search", filters, signedIn, http.StatusSeeOther).Header().Get("Location")
		page := parse(send(redirect, nil, signedIn, http.StatusOK))
		if text := page.Find("#results").Text(); !strings.Contains(text, "机器学习 1") || strings.Contains(text, "机器学习 2") || strings.Contains(text, "机器学习 3") {
			t.Fatalf("incorrect visible results: %.200s", text)
		}
		return page
	}
	if results(params, false).Find("form.saved-current").Length() != 0 {
		t.Fatal("guest saw a save form")
	}
	save := hidden(results(params, true).Find("form.saved-current"))
	if save.Get("csrf") != "fixture" || save.Has("task") || save.Has("view") {
		t.Fatal("missing admin CSRF or leaking round token")
	}
	save.Set("action", "create")
	send("/admin/saved", save, false, http.StatusUnauthorized)
	save.Set("csrf", "invalid")
	send("/admin/saved", save, true, http.StatusForbidden)
	save.Set("csrf", "fixture")
	save.Set("days", "bad")
	send("/admin/saved", save, true, http.StatusBadRequest)
	save.Set("days", "7")
	send("/admin/saved", save, true, http.StatusSeeOther)
	entry := parse(send("/admin/saved", nil, true, 200)).Find(".saved-entry")
	if entry.Length() != 1 || !strings.Contains(entry.Text(), "已启用") || !strings.Contains(entry.Text(), "共 1 个资源") || entry.Find("time").Length() == 0 {
		t.Fatalf("missing match status, count or timestamp: %s", entry.Text())
	}
	rerun := hidden(entry.Find(`form[action="/search"]`))
	for key := range params {
		if got := rerun.Get(key); got != params.Get(key) {
			t.Fatalf("rerun %s=%q, expected %q", key, got, params.Get(key))
		}
	}
	results(rerun, true)

	edit := parse(send("/admin/saved?edit=1", nil, true, 200))
	if edit.Find(`select[name="origin"] option[selected]`).AttrOr("value", "") != "web:fixture.test" {
		t.Fatal("edit form lost origin")
	}
	save.Set("id", "1")
	save.Set("revision", "1")
	save.Set("action", "edit")
	save.Set("cat", "invalid")
	send("/admin/saved", save, true, http.StatusBadRequest)
	save.Set("cat", "报告")
	save.Set("name", "测试报告")
	save.Set("action", "preview")
	send("/admin/saved", save, true, http.StatusOK)
	save.Set("action", "edit")
	send("/admin/saved", save, true, http.StatusSeeOther)
	send("/admin/saved", save, true, http.StatusBadRequest)
	if err := db.QueryRow(ctx, `SELECT count(*) FROM saved_searches s JOIN saved_matches m ON m.subscription=s.id AND m.revision=s.revision
 WHERE s.name='测试报告' AND s.revision=2 AND s.criteria->>'cat'='report' AND m.resource_id=2 AND NOT m.notified`).Scan(&n); err != nil || n != 1 {
		t.Fatal("edit failed to rebuild the correct baseline", n, err)
	}
}
