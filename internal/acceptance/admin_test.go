package acceptance

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
)

// A fresh install has a per-install secret; the first login must replace the password before
// any admin page is usable, and the login page stops showing the initial credentials after.
func TestInitialAdminMustChangePassword(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	if created, err := web.EnsureDefaultAdmin(ctx, pool, "admin", "unique-test-pass"); err != nil || !created {
		t.Fatalf("default admin: %v %v", created, err)
	}
	if created, _ := web.EnsureDefaultAdmin(ctx, pool, "admin", "unique-test-pass"); created {
		t.Fatal("default admin created twice")
	}
	cfg := testConfig(t)
	cfg.PrivateMode = true
	s, err := web.New(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	for _, path := range []string{"/", "/rss", "/api/search/online", "/search", "/mcp", "/r/123", "/api/resources", "/icon/example.org"} {
		res, e := c.Get(srv.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		res.Body.Close()
		if res.StatusCode != 401 || !strings.Contains(res.Header.Get("Cache-Control"), "no-store") {
			t.Fatalf("private leak %s %d", path, res.StatusCode)
		}
	}
	read := func(resp *http.Response, err error) (string, string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), resp.Request.URL.Path
	}
	post := func(path string, v url.Values) (string, string) {
		req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", srv.URL)
		return read(c.Do(req))
	}
	if body, _ := read(c.Get(srv.URL + "/admin/login")); strings.Contains(body, "unique-test-pass") {
		t.Fatal("login page exposes the initial credentials")
	}
	if _, path := post("/admin/login", url.Values{"username": {"admin"}, "password": {"unique-test-pass"}}); path != "/admin/password" {
		t.Fatalf("first login landed on %s, want /admin/password", path)
	}
	if _, path := read(c.Get(srv.URL + "/admin/sources")); path != "/admin/password" {
		t.Fatalf("admin page reachable before the password change: %s", path)
	}
	body, _ := read(c.Get(srv.URL + "/admin/password"))
	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(body)
	if csrf == nil {
		t.Fatal("no csrf token")
	}
	if b, _ := post("/admin/password", url.Values{"csrf": {csrf[1]}, "current": {"unique-test-pass"}, "new": {"unique-test-pass"}, "confirm": {"unique-test-pass"}}); !strings.Contains(b, "不同的新密码") {
		t.Fatal("initial password accepted as the new one")
	}
	if _, path := post("/admin/password", url.Values{"csrf": {csrf[1]}, "current": {"unique-test-pass"}, "new": {"a-better-secret"}, "confirm": {"a-better-secret"}}); path != "/admin" {
		t.Fatalf("after the change landed on %s", path)
	}
	if _, path := read(c.Get(srv.URL + "/admin/sources")); path != "/admin/sources" {
		t.Fatalf("admin pages still locked: %s", path)
	}
	if body, _ := read(c.Get(srv.URL + "/admin/login")); strings.Contains(body, "<code>linkradar</code>") {
		t.Fatal("login page still shows the initial password")
	}
}
