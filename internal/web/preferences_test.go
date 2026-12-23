package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestPreferenceScope(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	for browser, want := range map[string]string{
		"": "en", "zh-CN": "zh-CN", "zh-HK": "zh-TW", "de": "de", "fr-FR": "fr",
		"ja-JP,en;q=0.5": "ja", "nl-NL,de;q=0": "en", "*": "en",
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Language", browser)
		if lang, explicit := s.uiLanguage(r); explicit || lang != want || s.st(ctx).CollectionLanguage != "en" {
			t.Fatalf("new visitor with browser %q got %q, want %q", browser, lang, want)
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, r)
		if rec.Header().Get("Content-Language") != want || !strings.Contains(rec.Body.String(), "data-first-visit") ||
			!strings.Contains(rec.Body.String(), `name="ui" value="`+want+`" checked`) {
			t.Fatalf("wrong welcome language or prompt missing for %q", browser)
		}
	}
	session := strings.Repeat("x", 64)
	if _, err = db.Exec(ctx, `WITH a AS (INSERT INTO admin_users(username,password_hash) VALUES('admin','fixture') RETURNING id)
 INSERT INTO sessions(token_hash,user_id,csrf_token,expires_at) SELECT $1,id,'testtoken',now()+interval '1h' FROM a`, hashToken(session)); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	post := func(path, form string, admin bool, code int) *http.Response {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(form))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "application/json")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		if admin {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s: http %d %.150s", path, w.Code, w.Body.String())
		}
		return w.Result()
	}
	post("/admin/preferences", "ui=auto&display=en", false, 401)
	post("/admin/preferences", "ui=auto&display=en", true, 403)
	post("/preferences", "ui=en&display=xx", false, 400)
	t.Setenv("LR_NATIVE_DHT", "")
	if _, err := db.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,interval_seconds) VALUES('native-dht','native_dht','DHT',false,20) ON CONFLICT(id) DO UPDATE SET enabled=false`); err != nil {
		t.Fatal(err)
	}
	checkDHT := func(want bool) {
		t.Helper()
		var enabled bool
		if e := db.QueryRow(ctx, `SELECT enabled FROM sources WHERE id='native-dht'`).Scan(&enabled); e != nil || enabled != want {
			t.Fatalf("DHT consent %v, want %v (%v)", enabled, want, e)
		}
	}
	for _, admin := range []bool{false, true} {
		r := httptest.NewRequest("GET", "/?guide=sources", nil)
		if admin {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		body := w.Body.String()
		if !strings.Contains(body, `name="discovery_only"`) || !strings.Contains(body, "data-source-step") ||
			!strings.Contains(body, `data-dht-switch`) || strings.Contains(body, `name="password"`) == admin {
			t.Fatalf("wrong discovery controls for admin=%v", admin)
		}
	}
	post("/preferences", "ui=en&guide_dht=on", false, 401)
	checkDHT(false)
	if err := SetAdminPassword(ctx, db, "owner", "test-guide-password", false); err != nil {
		t.Fatal(err)
	}
	const choice = "ui=fr&username=owner&password=test-guide-password&guide_dht="
	post("/preferences", choice+"on", false, 204)
	checkDHT(true)
	post("/preferences", choice+"off", false, 204)
	checkDHT(false)
	post("/preferences", "ui=en&enable_dht=1", false, 204)
	checkDHT(false)
	guest := post("/preferences", "ui=en&display=ja", false, 204)
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Language", "zh-CN")
	for _, c := range guest.Cookies() {
		r.AddCookie(c)
	}
	if lang, _ := langOf(r); lang != "en" || s.displayLanguage(r) != "ja" || s.st(ctx).Guided {
		t.Fatal("guest preferences changed instance or ignored UI choice")
	}
	post("/admin/preferences", "csrf=testtoken&ui=en", true, 204)
	checkDHT(false)
	t.Setenv("LR_NATIVE_DHT", "false")
	post("/admin/preferences", "csrf=testtoken&ui=en&enable_dht=1", true, 403)
	checkDHT(false)
	t.Setenv("LR_NATIVE_DHT", "")
	post("/admin/preferences", "csrf=testtoken&ui=fr&discovery_only=1&enable_dht=1", true, 204)
	checkDHT(true)
	post("/preferences", "ui=de", false, 204)
	if s.st(ctx).CollectionLanguage != "en" || collectionLanguage("pt-BR") != "pt" || collectionLanguage("zh-TW") != "zh" {
		t.Fatal("collection language must follow only the administrator")
	}
	post("/admin/preferences", "csrf=testtoken&ui=auto&display=fr", true, 204)
	if !s.st(ctx).Guided || s.displayLanguage(httptest.NewRequest("GET", "/", nil)) != "fr" || s.displayLanguage(r) != "ja" {
		t.Fatal("default or guest preference lost")
	}
	post("/admin/preferences", "csrf=testtoken&ui=auto&display=", true, 204)
	if s.st(ctx).ResourceLanguage != "en" {
		t.Fatal("cannot follow interface language")
	}
	post("/admin/preferences", "csrf=testtoken&ui=de&display=ja", true, 204)
	newVisitor := httptest.NewRequest("GET", "/", nil)
	if ui, _ := s.uiLanguage(newVisitor); ui != "de" || s.displayLanguage(newVisitor) != "ja" || s.st(ctx).CollectionLanguage != "ja" {
		t.Fatal("interface and shared resource preferences coupled")
	}
	newVisitor.Header.Set("Accept-Language", "ru")
	if ui, saved := s.uiLanguage(newVisitor); ui != "ru" || saved || s.displayLanguage(newVisitor) != "ja" {
		t.Fatal("the first visit needs a local suggestion without changing shared preferences")
	}
	newVisitor.AddCookie(&http.Cookie{Name: "lr-guided", Value: "1"})
	if ui, _ := s.uiLanguage(newVisitor); ui != "de" {
		t.Fatal("skipping the welcome should leave the instance default in place")
	}
	post("/preferences", "ui=fr&display=ru", false, 204)
	if s.st(ctx).CollectionLanguage != "ja" {
		t.Fatal("guest changed worker preference")
	}
}

func TestCategoryResourceLanguage(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO resources(title,status,meta) VALUES
 ('The Book of Music','published','{"page_language":"ja"}'),
 ('日本語の本','published','{}'),('App 3.1','published','{}'),
 ('The Art of Cooking [audio:ja]','published','{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := ingest.IndexLanguages(ctx, db); err != nil {
		t.Fatal(err)
	}
	for l, n := range map[string]int{"": 4, "en": 1, "ja": 2, "und": 1, "zh": 0} {
		got, err := s.list(ctx, Filter{BrowseCategory: true, ResourceLanguage: l, Language: "en", Sort: "language", PerPage: 10})
		if err != nil || got.Total != n || len(got.Cards) != n {
			t.Fatalf("%s: %+v %v", l, got, err)
		}
		if (l == "" || l == "en") && got.Cards[0].Title != "The Book of Music" {
			t.Error(got.Cards[0].Title)
		}
	}
}

func TestLanguageWindowsAcrossCategories(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO resources(title,status,category,created_at)
 SELECT 'T'||i,'published',CASE WHEN i%2=0 THEN 'book' ELSE 'novel' END,now()-i*interval '1 second'
 FROM generate_series(1,610) i`); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"", "und", "en"} {
		if lang == "en" {
			if _, err := db.Exec(ctx, `INSERT INTO resource_languages(resource_id,codes) SELECT id,ARRAY['en'] FROM resources`); err != nil {
				t.Fatal(err)
			}
		}
		for _, p := range []int{6, 7} {
			got, err := s.list(ctx, Filter{Category: "book", BrowseCategory: true, ResourceLanguage: lang, Language: "en", Sort: "language", Page: p, PerPage: 100})
			if err != nil {
				t.Fatal(err)
			}
			if got.Total != 610 || len(got.Cards) != min(100, 610-(p-1)*100) || got.Cards[0].Title != map[int]string{6: "T501", 7: "T601"}[p] {
				t.Fatalf("language=%s page=%d total=%d count=%d", lang, p, got.Total, len(got.Cards))
			}
		}
	}
}

func TestCategoryLocaleAndPageBoundaries(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO resources(title,category,status) SELECT '文学散文集 '||i,'book','published' FROM generate_series(1,201) i;
 INSERT INTO resources(title,category,status) VALUES('The Book of Birds','book','published');
 INSERT INTO resource_languages SELECT id,ARRAY[case when title like 'The %' then 'en' else 'zh' end] FROM resources`); err != nil {
		t.Fatal(err)
	}
	for _, l := range []string{"zh-CN", "zh-TW", "en", "pt-BR", "ja", "de", "fr", "ko", "ru", "es", "th", "it"} {
		list := localizedLanguages(l)
		if len(list) != 11 || list[0].Code != "en" || list[0].Name == "" || (l == "zh-CN" && list[0].Name != "英语") {
			t.Fatalf("%s %+v", l, list)
		}
	}
	for _, tc := range []struct {
		locale, query string
		n             int
	}{
		{"zh-CN", "per_page=100", 100}, {"zh-TW", "page=2&per_page=100", 100}, {"zh-CN", "per_page=100&page=3", 2},
		{"en", "per_page=200", 200}, {"en", "per_page=180", 180}, {"pt-BR", "", 24}, {"en", "resource_lang=en", 1}, {"en", "per_page=180&resource_lang=all", 180}, {"en", "per_page=180&resource_lang=zh&page=2", 21},
	} {
		r := httptest.NewRequest("GET", "/c/book?"+tc.query, nil)
		r.AddCookie(&http.Cookie{Name: "lr-lang", Value: tc.locale})
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, r)
		html := rec.Body.String()
		if strings.Contains(html, `class="crumbs"`) || !strings.Contains(html, "rc-lang") || strings.Index(html, "data-language-filter") < strings.Index(html, `class="facet-more"`) {
			t.Error("category controls or language badge")
		}
		if tc.locale == "en" && tc.query == "per_page=180" && strings.Index(html, "The Book of Birds") > strings.Index(html, "文学散文集") {
			t.Error("English should rank first")
		}
		if rec.Code != 200 || strings.Count(html, `class="res-card"`) != tc.n || strings.Count(html, "data-page-size") != 1 || strings.Index(html, "data-page-size") < strings.LastIndex(html, `class="res-card"`) {
			t.Fatalf("locale %s query %s status %d cards %d", tc.locale, tc.query, rec.Code, strings.Count(html, `class="res-card"`))
		}
	}
}

func TestEducationFiltersUseSameLanguageAsCards(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO resources(title,category,status,tags) VALUES
 ('高一物理课程','k12','published','{高中,自然科学}'),
 ('小学数学课程','k12','published','{小学,数学}'),
 ('Elementary school math [language:en]','k12','published','{小学,数学}'),
 ('Q2','k12','published','{研究生}')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ingest.IndexLanguages(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		lang         string
		total, count int
	}{{"zh", 2, 1}, {"en", 1, 1}, {"und", 1, 0}, {"", 4, 2}} {
		cats, err := s.publicCategoriesFor(ctx, tc.lang)
		cat, _ := findCategory(cats, "course")
		if err != nil || cat == nil || cat.Count != tc.total {
			t.Fatalf("language %q got %+v %v", tc.lang, cat, err)
		}
		got := 0
		for _, g := range s.facetGroups(ctx, "course", []string{"course"}, tc.lang) {
			if g.Key == "level" {
				for _, v := range g.Values {
					if v.Value == "小学" {
						got = v.Count
					}
				}
			}
		}
		if got != tc.count {
			t.Errorf("%s primary count %d want %d", tc.lang, got, tc.count)
		}
	}
	req := httptest.NewRequest("GET", "/c/course?level=小学&resource_lang=zh", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || strings.Count(rec.Body.String(), `class="res-card"`) != 1 || !strings.Contains(rec.Body.String(), "小学数学课程") {
		t.Error("level selection did not restrict the category")
	}
}

func TestInvalidMirrorsInCatalog(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	s, err := New(db, &config.Config{AutoPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO resources(title,status) VALUES ('dead','published'),('mixed','published');
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 SELECT id,'direct',title,'https://example.org/'||title,'raw','invalid' FROM resources;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 SELECT id,'direct','second','https://example.org/second','raw','unchecked' FROM resources WHERE title='mixed'`)
	if err != nil {
		t.Fatal(err)
	}
	for check, n := range map[string]int{"": 1, "invalid": 2} {
		l, err := s.list(ctx, Filter{Check: check, PerPage: 24})
		if err != nil {
			t.Fatal(err)
		}
		if len(l.Cards) != n || l.Total != n || check == "" && l.Cards[0].Title != "mixed" {
			t.Fatalf("check %s got %+v", check, l)
		}
	}
}
