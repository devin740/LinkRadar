package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestAdminLocalizedSettings(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	s, err := New(db, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	st := s.Settings.Get(ctx)
	st.ProxyURL, st.ProxyMode = "http://fixture-proxy.invalid:7654", "fallback"
	st.AIEnabled, st.AIToken = true, "fixture-token-do-not-render"
	st.BackupAuto, st.BackupIntervalHours, st.BackupKeep = true, 15, 4
	if _, err := s.Settings.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	admin := strings.Repeat("admin", 10)
	if _, err := db.Exec(ctx, "INSERT INTO admin_users(username,password_hash) VALUES ('admin','unused')"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO sessions(token_hash,user_id,csrf_token,expires_at) VALUES ($1,1,'fixture',now()+interval '1 hour')", hashToken(admin)); err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	for locale, schedule := range map[string]string{"en": "Every 15 hours, keep 4 backups", "zh-CN": "自动备份：每 15 小时，保留 4 份"} {
		req := httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: admin})
		req.AddCookie(&http.Cookie{Name: "lr-lang", Value: locale})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d", locale, w.Code)
		}
		body := w.Body.String()
		if strings.Contains(body, st.ProxyURL) || strings.Contains(body, st.AIToken) {
			t.Fatalf("%s: settings leaked a credential", locale)
		}
		doc, err := goquery.NewDocumentFromReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(doc.Find(".panel-head").Text(), schedule) {
			t.Fatalf("%s: missing saved backup schedule %q", locale, schedule)
		}
		for _, selector := range []string{
			"input[name=keep_proxy][value='1']",
			"select[name=proxy_mode] option[value=fallback][selected]",
			"input[name=ai_enabled][checked]",
			"input[name=clear_token]",
		} {
			if doc.Find(selector).Length() != 1 {
				t.Errorf("%s: setting not reflected by %s", locale, selector)
			}
		}
	}
}
