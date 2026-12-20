package acceptance

import (
	"encoding/json"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/web"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDesktopParity(t *testing.T) {
	pool := testdb.New(t)
	svc, e := web.New(pool, testConfig(t))
	if e != nil {
		t.Fatal(e)
	}
	ctx := t.Context()
	work := svc.Workbench(true)
	visit := func(t *testing.T, route string, args ...string) wire.Page {
		t.Helper()
		c := wire.Command{Route: route, Locale: "zh-CN"}
		for i := 0; i < len(args); i += 2 {
			c.Fields = append(c.Fields, wire.Field{Key: args[i], Value: args[i+1]})
		}
		page, status := work(ctx, c, len(args) > 0, true, "fixture", "localhost")
		if status != 200 {
			t.Fatal(route, status, page.Message)
		}
		return page
	}
	t.Run("ServerPreferences", func(t *testing.T) {
		remote := svc.Workbench(false)
		cmd := wire.Command{Route: "/admin/preferences", Locale: "zh-CN", Fields: []wire.Field{{Key: "ui", Value: "ja"}, {Key: "display", Value: "en"}}}
		page, code := remote(ctx, cmd, true, true, "admin", "localhost")
		if code != 200 {
			t.Fatal(code, page.Message)
		}
		st := svc.Settings.Get(ctx)
		if st.UILanguage != "ja" || st.CollectionLanguage != "en" {
			t.Fatal(st.UILanguage, st.CollectionLanguage)
		}
		for _, c := range page.Controls {
			if c.Role == "option" && c.Value == "ja" && c.Checked && page.Controls[c.Parent].Name == "ui" {
				return
			}
		}
		t.Fatal("stored server language masked by device locale")
	})
	t.Run("Registry", func(t *testing.T) {
		const catalog = `{"schema":"LinkRadar.source-catalog/1.0","records":[{"id":"guten","homepage":"https://example.org/","name":"MyCatalogBook","group":"core","mode":"F"}]}`
		cmd := wire.Command{Route: "/admin/registry", Fields: []wire.Field{{Key: "action", Value: "dry-run"}, {Key: "catalog", Value: catalog}}}
		if _, code := work(ctx, cmd, true, false, "reader", "localhost"); code != 403 {
			t.Fatal(code)
		}
		preview := visit(t, cmd.Route, "action", "dry-run", "catalog", catalog)
		var count int
		if e := pool.QueryRow(ctx, "select count(*) from registry_current").Scan(&count); e != nil || count != 0 || preview.Total != 1 {
			t.Fatal(count, e, preview.Message)
		}
		visit(t, cmd.Route, "action", "apply", "catalog", catalog)
		page := visit(t, "/admin/registry?source=MyCatalogBook")
		data, _ := json.Marshal(page.Controls)
		if !strings.Contains(string(data), "MyCatalogBook") {
			t.Fatal("not shown")
		}
		visit(t, cmd.Route, "action", "lock", "id", "guten")
		visit(t, cmd.Route, "action", "unlock", "id", "guten")
		visit(t, cmd.Route, "action", "withdraw", "id", "1")
		if e := pool.QueryRow(ctx, "select count(*) from registry_current").Scan(&count); e != nil || count != 0 {
			t.Fatal(count, e)
		}
	})
	t.Run("ControlConstraints", func(t *testing.T) {
		page := visit(t, "/admin/categories")
		raw, _ := json.Marshal(page.Controls)
		if !strings.Contains(string(raw), `"step":"0.05"`) {
			t.Error("lost fractional rule weight step")
		}
		if !strings.Contains(string(raw), `"pattern":`) {
			t.Error("lost slug validation")
		}
		for _, node := range visit(t, "/admin/collect").Controls {
			if node.Target == "/admin/collect#crawler" {
				t.Fatal("same-page navigation reloads the form")
			}
		}
	})
	t.Run("WriteError", func(t *testing.T) {
		_, status := work(ctx, wire.Command{Route: "/admin/categories", Fields: []wire.Field{{Key: "action", Value: "add_rule"}, {Key: "weight", Value: "0.5"}, {Key: "pattern", Value: "re:["}}}, true, true, "fixture", "localhost")
		if status != 422 {
			t.Fatalf("rejected input reported as success %d", status)
		}
	})
	t.Run("PublishedLinks", func(t *testing.T) {
		var id string
		if e := pool.QueryRow(ctx, `INSERT INTO resources(title,category,origin_source,status) VALUES('Feed test','book','fixture','published') RETURNING id::text`).Scan(&id); e != nil {
			t.Fatal(e)
		}
		key := strings.Repeat("Z", 40)
		h := svc.LocalReadOnly("localhost", key)
		for _, path := range []string{"/feed.xml", "/api/v1/search", "/api/v1/resources/" + id} {
			r := httptest.NewRequest("GET", path, nil)
			r.Host = "localhost"
			r.Header.Set("Authorization", "Bearer "+key)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 || !strings.Contains(w.Body.String(), "http://localhost/api/v1/resources/"+id) || strings.Contains(w.Body.String(), key) {
				t.Errorf("unusable session link in %s: %d %.370s", path, w.Code, w.Body.String())
			}
		}
	})
	t.Run("ScopedUpdates", func(t *testing.T) {
		if _, e := pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,interval_seconds) VALUES('fixture-a','rss','a',true,600),('fixture-b','rss','b',true,600)`); e != nil {
			t.Fatal(e)
		}
		visit(t, "/admin/collect", "section", "sites", "interval_fixture-a", "15")
		var ok bool
		if err := pool.QueryRow(ctx, `SELECT (SELECT NOT enabled AND interval_seconds=900 FROM sources WHERE id='fixture-a') AND (SELECT enabled AND interval_seconds=600 FROM sources WHERE id='fixture-b')`).Scan(&ok); err != nil || !ok {
			t.Error("updating one site changed unrelated sources", err)
		}
	})
	t.Run("RulePages", func(t *testing.T) {
		if _, e := pool.Exec(ctx, `INSERT INTO classification_rules(category,kind,pattern,weight,enabled) SELECT 'book','keyword','DeskRule'||lpad(i::text,5,'0'),0.65,true FROM generate_series(1,5000) i`); e != nil {
			t.Fatal(e)
		}
		page := visit(t, "/admin/categories?q=DeskRule&page=2&per_page=24")
		var found []string
		for _, c := range page.Controls {
			if c.Role == "text" && strings.HasPrefix(c.Text, "DeskRule") {
				found = append(found, c.Text)
			}
		}
		if len(found) != 24 || found[0] != "DeskRule00025" || found[23] != "DeskRule00048" {
			t.Fatalf("wrong rule page, got %d", len(found))
		}
		if len(visit(t, "/admin/categories").Controls) > 12000 {
			t.Error("unbounded rules page")
		}
	})
	t.Run("Sources", func(t *testing.T) {
		if _, e := pool.Exec(ctx, `INSERT INTO sources(id,name,kind,enabled) SELECT 's-fixture-'||lpad(i::text,5,'0'),'FeedTest'||lpad(i::text,5,'0'),'rss',false FROM generate_series(1,1500) i`); e != nil {
			t.Fatal(e)
		}
		for _, route := range []string{"/admin/sources?q=FeedTest&page=2&per_page=24", "/admin/collect?q=FeedTest&page=2&per_page=24"} {
			page := visit(t, route)
			var n int
			for _, c := range page.Controls {
				if c.Role == "link" && strings.HasPrefix(c.Target, "/admin/sources/s-fixture-") {
					n++
				}
			}
			if n != 24 {
				t.Errorf("wrong source count %s: %d", route, n)
			}
		}
	})
}
