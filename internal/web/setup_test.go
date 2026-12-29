package web

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
	"golang.org/x/crypto/bcrypt"
)

func TestFirstAdministrator(t *testing.T) {
	pool := testdb.New(t)
	cfg := &config.Config{SetupToken: strings.Repeat("s", 32), PrivateMode: true}
	s, err := New(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	visit := func(path, method, origin string, form url.Values, code int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Sec-Fetch-Site", origin)
		r.Header.Set("Accept-Language", "ja-JP")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s got %d: %.200s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	visit("/", "GET", "", nil, 303)
	body := visit("/setup", "GET", "", nil, 200)
	if !strings.Contains(body, `value="ja" checked`) || !strings.Contains(body, "管理者アカウントの作成") || strings.Count(body, `name="ui"`) != 12 || strings.Contains(body, cfg.SetupToken) {
		t.Fatal("setup options or secret leak")
	}
	pass := "installation-test-only"
	form := url.Values{"token": {"bad"}, "username": {"owner"}, "password": {pass}, "confirm": {pass}, "ui": {"fr"}}
	visit("/setup", "POST", "cross-site", form, 403)
	if retry := visit("/setup", "POST", "same-origin", form, 200); !strings.Contains(retry, `value="fr" checked`) || !strings.Contains(retry, "Vérifiez le code") {
		t.Fatal("setup lost chosen language after validation")
	}
	form.Set("token", cfg.SetupToken)
	form.Set("confirm", "bad")
	visit("/setup", "POST", "same-origin", form, 200)
	form.Set("confirm", pass)
	if _, err := pool.Exec(t.Context(), `INSERT INTO settings(key,value) VALUES('app','{"site_name":"Example"}') ON CONFLICT (key) DO UPDATE SET value=settings.value||excluded.value`); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/setup", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 303 || w.Header().Get("Location") != "/admin/guide" {
		t.Fatalf("wizard did not continue: %d %s", w.Code, w.Header().Get("Location"))
	}
	guide := httptest.NewRequest("GET", "/admin/guide", nil)
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == sessionCookie && cookie.HttpOnly {
			guide.AddCookie(cookie)
		}
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, guide)
	if w.Code != 303 || w.Header().Get("Location") != "/?guide=sources" {
		t.Fatalf("missing authenticated session: %d %s", w.Code, w.Header().Get("Location"))
	}
	if st := s.st(t.Context()); st.SiteName != "Example" || st.UILanguage != "fr" || st.ResourceLanguage != "fr" || !st.Guided {
		t.Error("preferences not merged")
	}
	visit("/setup", "GET", "", nil, 404)
	form.Set("username", "other")
	visit("/setup", "POST", "same-origin", form, 404)
	var hash string
	if err := pool.QueryRow(t.Context(), `SELECT password_hash FROM admin_users WHERE username='owner' AND NOT must_change_password`).Scan(&hash); err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(pass)) != nil {
		t.Fatal("bad administrator", err)
	}
	if added, err := EnsureDefaultAdmin(t.Context(), pool, "legacy", pass); err != nil || added {
		t.Fatal(added, err)
	}
}

func TestFirstAdminRollback(t *testing.T) {
	pool := testdb.New(t)
	cfg := &config.Config{SetupToken: strings.Repeat("a", 32)}
	s, err := New(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `ALTER TABLE sessions ADD CONSTRAINT reject_session CHECK(false) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	f := url.Values{"ui": {"fr"}, "username": {"owner"}, "password": {"installation-test"}, "confirm": {"installation-test"}, "token": {cfg.SetupToken}}
	r := httptest.NewRequest("POST", "/setup", strings.NewReader(f.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 500 || !s.needsSetup(r) {
		t.Fatalf("failed session left a partial account: %d", w.Code)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie {
			t.Error("issued session after rollback")
		}
	}
}
