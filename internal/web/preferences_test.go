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
	guest := post("/preferences", "ui=en&display=ja", false, 204)
	r := httptest.NewRequest("GET", "/", nil)
	for _, c := range guest.Cookies() {
		r.AddCookie(c)
	}
	if lang, _ := langOf(r); lang != "en" || s.displayLanguage(r) != "ja" || s.st(ctx).Guided {
		t.Fatal("guest preferences changed instance or ignored UI choice")
	}
	post("/admin/preferences", "csrf=testtoken&ui=auto&display=fr", true, 204)
	if !s.st(ctx).Guided || s.displayLanguage(httptest.NewRequest("GET", "/", nil)) != "fr" || s.displayLanguage(r) != "ja" {
		t.Fatal("default or guest preference lost")
	}
	post("/admin/preferences", "csrf=testtoken&ui=auto&display=", true, 204)
	if s.st(ctx).ResourceLanguage != "" {
		t.Fatal("cannot follow interface language")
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
	for _, lang := range []string{"", "und"} {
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
