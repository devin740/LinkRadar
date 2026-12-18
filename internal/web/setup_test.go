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
	visit("/setup", "POST", "same-origin", form, 303)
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
