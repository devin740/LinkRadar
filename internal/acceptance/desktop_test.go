package acceptance

import (
	"encoding/json"
	"fmt"
	"github.com/devin740/LinkRadar/internal/clientapi"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClientRounds(t *testing.T) {
	f := setup(t)
	f.unblock()
	call := func(method, path, body, token string, code int, v any) {
		t.Helper()
		r := httptest.NewRequest(method, wire.Prefix+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s want %d got %d %s", path, code, w.Code, w.Body.String())
		}
		if v != nil {
			if e := json.Unmarshal(w.Body.Bytes(), v); e != nil {
				t.Fatal(e)
			}
		}
	}
	pair := func() string {
		code, e := clientapi.Issue(t.Context(), f.pool, false)
		if e != nil {
			t.Fatal(e)
		}
		body := fmt.Sprintf(`{"request_id":"%s"}`, code)
		var auth wire.Exchange
		call("POST", "/pair", body, "", 200, &auth)
		call("POST", "/pair", body, "", 401, nil)
		return auth.Token
	}
	token, other := pair(), pair()
	var catalog, detail wire.Page
	call("GET", "/apps?provider=Visio&kind=Linux&category=office", "", token, 200, &catalog)
	if len(catalog.Apps) == 0 || catalog.Apps[0].Repo != "jgraph/drawio-desktop" || len(catalog.Options) == 0 {
		t.Fatal("missing Linux Visio alternative")
	}
	call("GET", "/apps?topic=jgraph%2Fdrawio-desktop", "", token, 200, &detail)
	if len(detail.Apps) != 1 || len(detail.Apps[0].Packages) < 2 {
		t.Fatal("missing application assets")
	}
	for _, p := range detail.Apps[0].Packages {
		if p.URL == "" || p.Name == "" || p.OS == "" {
			t.Fatal("incomplete installer")
		}
	}
	call("GET", "/apps?topic=unknown%2Fapp", "", token, 404, nil)
	call("GET", "/sources", "", token, 403, nil)
	call("GET", "/activity", "", token, 403, nil)
	call("PUT", "/collection/network", "{}", token, 403, nil)
	call("POST", "/sources/rss", "{}", token, 403, nil)
	call("POST", "/saved/create", `{"q":"fixture"}`, token, 403, nil)
	for _, scope := range []string{"library", "dht"} {
		var local, listed wire.Page
		call("POST", "/searches", fmt.Sprintf(`{"request_id":"only-%s","scope":%q,"q":%q}`, scope, scope, term), token, 200, &local)
		call("GET", "/searches/"+local.ID+"/results", "", token, 200, &listed)
		call("GET", "/searches/"+local.ID+"/facets", "", token, 200, nil)
		call("GET", "/searches/"+local.ID+"/results", "", other, 404, nil)
		if listed.Scope != scope || listed.Status != "completed" || scope == "dht" && listed.Total != 0 || f.calls.Load() != 0 {
			t.Fatal("local search escaped scope", scope)
		}
	}
	call("POST", "/searches", `{"request_id":"bad","scope":"invalid","q":"test"}`, token, 400, nil)
	for i, want := range []int{3, 1, 0} {
		var sub, again, results wire.Page
		body := fmt.Sprintf(`{"request_id":"round-%d","q":%q,"scope":"online","filter":{"language":"en","prefer":"ja"}}`, i, term)
		call(http.MethodPost, "/searches", body, token, 202, &sub)
		call(http.MethodPost, "/searches", body, token, 202, &again)
		call("POST", "/searches", fmt.Sprintf(`{"request_id":"round-%d","q":%q,"scope":"online","filter":{"category":"game","language":"ja"}}`, i, term), token, 409, nil)
		if again.ID != sub.ID {
			t.Fatal("duplicate submission")
		}
		runPending(t, f.rt, jobs.LaneInteractive)
		path := "/searches/" + sub.ID + "/results"
		call("GET", path, "", other, 404, nil)
		call("GET", path, "", token, 200, &results)
		var merged wire.Page
		call("GET", path+"?kind=mix&presentation=desktop", "", token, 200, &merged)
		if merged.Scope != "hybrid" || merged.Total < results.Total {
			t.Fatalf("lost online evidence: %+v", merged)
		}
		call("GET", path+"?kind=mix", "", other, 404, nil)
		var progress wire.Page
		call("GET", "/searches/"+sub.ID, "", token, 200, &progress)
		call("GET", "/searches/"+sub.ID, "", other, 404, nil)
		if len(progress.Items) > 0 || progress.Version != results.Version || progress.Status != results.Status {
			t.Fatal("invalid lightweight search update")
		}
		if results.Language != "en" {
			t.Fatal("search language not persisted")
		}
		if results.Total != want || len(results.Items) != want {
			t.Fatalf("round %d got %#v", i, results)
		}
		facetPath := "/searches/" + sub.ID + "/facets?version=" + results.Version
		call("GET", facetPath, "", other, 404, nil)
		var all wire.Page
		call("GET", facetPath, "", token, 200, &all)
		n := 0
		for _, x := range all.Options {
			if x.Kind == "category" {
				n += x.Count
			}
			if x.Kind == "provider" && x.Value == "baidu" {
				t.Fatal("historical provider leaked into facets")
			}
		}
		if n != want {
			t.Fatal("incorrect result scope", n, want)
		}
		if i == 0 {
			if _, err := f.pool.Exec(t.Context(), `INSERT INTO search_references(task_id,version,engine,variant,title,page,rights) VALUES($1,1,'X',0,'Publisher','https://example.org/book','Public')`, sub.ID); err != nil {
				t.Fatal(err)
			}
			var reference wire.Page
			call("GET", path+"?engine=X", "", token, 200, &reference)
			if len(reference.References) != 1 || reference.References[0].Info != "Public" {
				t.Fatal("missing publisher metadata")
			}
			var matched wire.Page
			call("GET", path+"?presentation=desktop&engine=X", "", token, 200, &matched)
			if len(matched.References) > 0 {
				t.Fatal("unrelated result appeared in desktop view")
			}
			for _, query := range []string{"?version=0", "?engine=Y"} {
				var noRef wire.Page
				call("GET", path+query, "", token, 200, &noRef)
				if len(noRef.References) != 0 {
					t.Fatal("reference escaped search snapshot")
				}
			}
			var single, links wire.Page
			call("GET", path+"?engine=X", "", token, 200, &single)
			if single.Total != 2 {
				t.Fatal("engine filter", single.Total)
			}
			for _, v := range single.Items {
				call("GET", "/resources/"+v.ID+"?search_id="+sub.ID+"&version="+results.Version+"&engine=X", "", token, 200, &links)
				if len(links.Items) == 0 {
					t.Fatal("missing attributed links")
				}
				for _, l := range links.Items {
					if l.Info != "X" || !l.Current {
						t.Fatal("different engine leaked")
					}
				}
			}
			call("GET", path+"?engine=missing", "", token, 200, &single)
			if single.Total != 0 {
				t.Fatal("unknown engine should match nothing")
			}
			var tiny wire.Page
			call("GET", path+"?per_page=1&page=2&sort=language&prefer=en", "", token, 200, &tiny)
			if tiny.Pages != 3 || len(tiny.Items) != 1 {
				t.Fatal("bad page size")
			}
			var filtered wire.Page
			call("GET", path+"?provider=baidu", "", token, 200, &filtered)
			if filtered.Total != 0 {
				t.Fatal("historical link leaked")
			}
		}
		if f.calls.Load() != int32(2*(i+1)) {
			t.Fatal("outbound count", f.calls.Load())
		}
	}
	t.Run("Hybrid", func(t *testing.T) {
		var sub, listed, round, facets wire.Page
		call("POST", "/searches", `{"request_id":"hybrid-one","q":"LR-Fixture","scope":"hybrid"}`, token, 202, &sub)
		if sub.Scope != "hybrid" {
			t.Fatal(sub.Scope)
		}
		call("POST", "/searches", `{"request_id":"hybrid-one","q":"LR-Fixture","scope":"online"}`, token, 409, nil)
		path := "/searches/" + sub.ID
		call("GET", path+"/results", "", token, 200, &listed)
		if listed.Total < 1 || listed.Scope != "hybrid" || listed.Items[0].Origin != "本机收录库" {
			t.Fatal("historical hits missing", listed.Total, listed.Scope)
		}
		call("GET", path+"/facets", "", token, 200, &facets)
		if len(facets.Options) == 0 {
			t.Fatal("hybrid facets")
		}
		call("GET", "/resources/"+listed.Items[0].ID+"?search_id="+sub.ID, "", token, 200, nil)
		call("GET", path+"/results?kind=round", "", token, 200, &round)
		if round.Total != 0 {
			t.Fatal("history leaked into active round")
		}
		call("GET", path+"/index", "", other, 404, nil)
		if _, e := f.pool.Exec(t.Context(), `INSERT INTO sources(id,name,kind,enabled) VALUES ('meta-gutenberg','Fixture','metadata',true) ON CONFLICT(id) DO UPDATE SET enabled=true`); e != nil {
			t.Fatal(e)
		}
		var data strings.Builder
		data.WriteString("Text#,Title,Authors,Language\n")
		for i := 1; i <= 25; i++ {
			fmt.Fprintf(&data, "%d,%s %02d,Author,en\n", i, term, i)
		}
		if n, e := f.rt.ImportCatalog(t.Context(), "meta-gutenberg", strings.NewReader(data.String())); e != nil || n != 25 {
			t.Fatal(n, e)
		}
		var first, second wire.Page
		calls := f.calls.Load()
		call("GET", path+"/index", "", token, 200, &first)
		call("GET", path+"/index?page=2", "", token, 200, &second)
		if len(first.References) != 24 || second.Page != 2 || len(second.References) != 1 || first.Pages != 2 || f.calls.Load() != calls {
			t.Fatal("metadata pagination", len(first.References), len(second.References), first.Pages, second.Page)
		}
		runPending(t, f.rt, jobs.LaneInteractive)
	})
	for _, path := range []string{"/overview", "/facets/catalog", "/facets/code", "/facets/sites", "/sites?provider=none", "/code?sort=forks"} {
		call("GET", path, "", token, 200, nil)
	}
	for _, path := range []string{"/preferences", "/devices"} {
		call("GET", path, "", token, 403, nil)
	}
	call("POST", "/devices/pair", "{}", token, 403, nil)
	call("POST", "/devices/invalid/revoke", "{}", token, 403, nil)
	call("PUT", "/preferences", "{}", token, 403, nil)
	code, e := clientapi.Issue(t.Context(), f.pool, true)
	if e != nil {
		t.Fatal(e)
	}
	var admin wire.Exchange
	call("POST", "/pair", fmt.Sprintf(`{"request_id":"%s"}`, code), "", 200, &admin)
	var caps wire.Session
	call("GET", "/capabilities", "", admin.Token, 200, &caps)
	call("GET", "/storage", "", admin.Token, 403, nil)
	call("POST", "/storage/rehearse", `{"name":"some.dump"}`, admin.Token, 403, nil)
	call("GET", "/library/categories", "", token, 403, nil)
	call("GET", "/pending", "", token, 403, nil)
	call("POST", "/library/import", "{}", token, 403, nil)
	call("POST", "/sources/a/reset", "{}", token, 403, nil)
	call("GET", "/pending", "", admin.Token, 200, nil)
	var activity wire.Page
	call("GET", "/activity", "", admin.Token, 200, &activity)
	call("PUT", "/collection/network", "{}", admin.Token, 404, nil)
	if activity.Activity == nil || activity.Status == "running" {
		t.Fatal("no discover task is running")
	}
	for _, bad := range []string{"http://example.org/rss", "https://127.0.0.1/feed", "https://user:pass@example.org", "https://localhost", "https://example.org/?secret=bad"} {
		call("POST", "/sources/rss", fmt.Sprintf(`{"name":"Test","q":%q}`, bad), admin.Token, 400, nil)
	}
	const feed = `{"name":"Public test","q":"https://example.org/test.xml","enabled":false}`
	call("POST", "/sources/rss", feed, admin.Token, 200, nil)
	call("POST", "/sources/rss", feed, admin.Token, 409, nil)
	var src wire.Page
	call("GET", "/sources?check=disabled&tag=Public", "", admin.Token, 200, &src)
	if len(src.Items) != 1 || src.Items[0].Enabled || src.Items[0].Run == nil || src.Items[0].Run.Backfill {
		t.Fatal("bad feed state")
	}
	call("GET", "/library/categories", "", admin.Token, 200, nil)
	call("POST", "/library/import", `{"name":"Example","q":"https://pan.quark.cn/s/0a1b2c3d4e5f"}`, admin.Token, 200, nil)
	var id string
	if err := f.pool.QueryRow(t.Context(), `SELECT id::text FROM resources WHERE origin_source='desktop-import' LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	var info wire.Page
	call("GET", "/library/"+id, "", admin.Token, 200, &info)
	body := fmt.Sprintf(`{"name":"Manual item","revision":"%s","filter":{"category":"video","tag":"Fixture"}}`, info.Items[0].Revision)
	call("POST", "/library/"+id+"/edit", body, token, 403, nil)
	call("POST", "/library/"+id+"/edit", body, admin.Token, 200, nil)
	call("POST", "/library/"+id+"/edit", body, admin.Token, 404, nil)
	call("GET", "/library/"+id, "", admin.Token, 200, &info)
	if info.Items[0].Title != "Manual item" || len(info.Items[0].Tags) != 1 || info.Items[0].Detail != "video" {
		t.Fatal("resource update")
	}
	call("GET", "/origins", "", token, 403, nil)
	call("GET", "/sources/webcrawl/settings", "", token, 403, nil)
	var inventory wire.Page
	// The builtin inventory spans multiple pages. Check every entry in order.
	for offset := 0; offset < len(crawler.DefaultSeeds); offset += 50 {
		inventory = wire.Page{}
		call("GET", fmt.Sprintf("/origins?category=inventory&per_page=50&page=%d", offset/50+1), "", admin.Token, 200, &inventory)
		if inventory.Inventory == nil || inventory.Total != len(crawler.DefaultSeeds) || len(inventory.Items) != min(50, len(crawler.DefaultSeeds)-offset) {
			t.Fatalf("incomplete seed inventory at %d", offset)
		}
		for j, item := range inventory.Items {
			if item.Title != crawler.DefaultSeeds[offset+j] {
				t.Fatalf("unexpected seed at %d", offset+j)
			}
		}
	}
	if _, e := f.pool.Exec(t.Context(), `INSERT INTO sources(id,name,kind) VALUES('webcrawl','Web','webcrawl'),('directory','Directory','directory'),('netsearch','Search','netsearch') ON CONFLICT DO NOTHING`); e != nil {
		t.Fatal(e)
	}
	var cfg wire.Page
	call("GET", "/sources/netsearch/settings", "", token, 403, nil)
	for _, allow := range []bool{false, true, false} {
		call("GET", "/sources/netsearch/settings", "", admin.Token, 200, &cfg)
		call("PUT", "/sources/netsearch/settings", fmt.Sprintf(`{"revision":%q,"external_search":%t,"interval":120,"batch":5}`, cfg.Items[0].Revision, allow), admin.Token, 200, nil)
		call("GET", "/origins", "", admin.Token, 200, &inventory)
		if inventory.Inventory.External != allow || !allow && inventory.Inventory.Available != 0 {
			t.Fatal("external search opt-in mismatch")
		}
	}
	call("GET", "/sources/webcrawl/settings", "", admin.Token, 200, &cfg)
	if cfg.Items[0].AutoCrawl == nil || *cfg.Items[0].AutoCrawl {
		t.Fatal("autonomous crawling must be opt-in")
	}
	call("PUT", "/sources/webcrawl/settings", fmt.Sprintf(`{"revision":%q,"interval":120,"enabled":true,"auto_crawl":true,"auto_continuous":true,"auto_publish":false}`, cfg.Items[0].Revision), admin.Token, 200, nil)
	call("GET", "/sources/webcrawl/settings", "", admin.Token, 200, &cfg)
	if cfg.Items[0].AutoCrawl == nil || !*cfg.Items[0].AutoCrawl || cfg.Items[0].AutoContinuous == nil || !*cfg.Items[0].AutoContinuous {
		t.Fatal("automatic settings lost")
	}
	rev := cfg.Items[0].Revision
	call("PUT", "/sources/webcrawl/settings", fmt.Sprintf(`{"revision":%q,"interval":120,"q":"http://127.0.0.1"}`, rev), admin.Token, 400, nil)
	patch := fmt.Sprintf(`{"revision":%q,"interval":120,"q":"docs.example.org","enabled":false,"name":"excluded.example.org"}`, rev)
	call("PUT", "/sources/webcrawl/settings", patch, admin.Token, 200, nil)
	call("PUT", "/sources/webcrawl/settings", patch, admin.Token, 409, nil)
	if count(t, f.pool, "SELECT count(*) FROM sources WHERE id IN ('directory','webcrawl') AND config->>'no_builtin_seeds'='true'") != 2 {
		t.Fatal("desktop left the directory and resource seed switches out of sync")
	}
	if count(t, f.pool, `SELECT count(*) FROM sources WHERE id='webcrawl' AND config @> '{"auto_crawl":true,"auto_continuous":true,"auto_publish":false}'`) != 1 {
		t.Fatal("legacy client unexpectedly changed autonomous mode")
	}
	call("GET", "/origins?category=custom", "", admin.Token, 200, &inventory)
	if inventory.Total != 1 || inventory.Inventory.Configured != 1 || inventory.Inventory.DefaultSeeds {
		t.Fatal("custom seeds not effective")
	}
	_, err := f.pool.Exec(t.Context(), `UPDATE resources SET category='movie',tags=ARRAY['剧情','2025','中国大陆','Fixture'] WHERE id=$1`, id)
	if err != nil {
		t.Fatal(err)
	}
	var match wire.Page
	if _, e := f.pool.Exec(t.Context(), `INSERT INTO resource_languages(resource_id,codes) VALUES($1,ARRAY['ja','en']) ON CONFLICT(resource_id) DO UPDATE SET codes=excluded.codes`, id); e != nil {
		t.Fatal(e)
	}
	call("GET", "/catalog?origin=desktop-import&language=ja", "", admin.Token, 200, &match)
	if match.Total != 1 || len(match.Items[0].Languages) != 2 {
		t.Fatal("missing multilingual resource")
	}
	call("GET", "/catalog?origin=desktop-import&language=und", "", admin.Token, 200, &match)
	if match.Total != 0 {
		t.Fatal("known language reported as unknown")
	}
	call("GET", "/catalog?category=video&genre=剧情&year=2025&region=中国大陆&tag=Fixture&language=en&days=1&origin=desktop-import", "", admin.Token, 200, &match)
	if match.Total != 1 || match.Items[0].ID != id {
		t.Fatal("missing intersection of facets")
	}
	call("GET", "/facets/catalog?category=video&origin=desktop-import", "", admin.Token, 200, &match)
	found := map[string]bool{}
	for _, v := range match.Options {
		found[v.Kind] = true
	}
	if !found["genre"] || !found["region"] || !found["year"] || !found["tag"] || !found["language"] {
		t.Fatal("missing section dimensions", match.Options)
	}
	call("POST", "/saved/create", `{"name":"Facet alert","q":"Manual","filter":{"category":"video","genre":"剧情","year":"2025","fmt":"4K","language":"en","days":7}}`, admin.Token, 200, nil)
	call("GET", "/saved", "", admin.Token, 200, &match)
	if len(match.Items) == 0 || match.Items[0].Criteria.Format != "4K" || match.Items[0].Criteria.Year != "2025" || match.Items[0].Criteria.Language != "en" {
		t.Fatal("saved filters lost")
	}
	if _, e := f.pool.Exec(t.Context(), `
 INSERT INTO sites(host,url,title,category,status,resource_pages,resource_links,discovered_from,tags)
 VALUES ('alpha.example.org','https://alpha.example.org','Test Alpha','uncategorized','ok',2,3,'seed',ARRAY['Alpha']);
 INSERT INTO repos(id,full_name,topics,stars,language) VALUES(876501,'Fixture/Demo',ARRAY['fixture','win32'],9,'Go');
 INSERT INTO repo_star_history(repo_id,day,stars) VALUES(876501,current_date-7,3),(876501,current_date,9);
 INSERT INTO resources(title,category,origin_source,tags) SELECT 'Page '||i,'book','paged',ARRAY[CASE WHEN i=1 THEN 'Rare' ELSE 'Common' END] FROM generate_series(1,31) i;`); e != nil {
		t.Fatal(e)
	}
	call("GET", "/facets/catalog?category=book&origin=paged", "", token, 200, &match)
	rare := false
	for _, f := range match.Options {
		if f.Value == "Rare" && f.Count == 1 {
			rare = true
		}
	}
	if !rare {
		t.Fatal("facets missing a value from page 2")
	}
	call("GET", "/catalog?origin=paged&tag=Rare", "", token, 200, &match)
	if match.Total != 1 {
		t.Fatal("rare tag match")
	}
	call("GET", "/origins?category=resources&tag=alpha", "", admin.Token, 200, &match)
	if match.Total != 1 || match.Items[0].Origin != "web:alpha.example.org" || !match.Items[0].Current || match.Inventory.Total != match.Inventory.Sources+1 {
		t.Fatal("website union count or origin")
	}
	call("GET", "/sites?check=resources&tag=Alpha&sort=resource", "", token, 200, &match)
	if match.Total != 1 || match.Items[0].Detail != "2" {
		t.Fatal("site facet")
	}
	call("GET", "/code?tag=Go&topic=fixture&sort=growth", "", token, 200, &match)
	if match.Total != 1 || match.Items[0].Tags[0] != "fixture" {
		t.Fatal("repository topic")
	}
	if _, err := f.pool.Exec(t.Context(), `
    INSERT INTO repos(id,full_name,topics,stars,forks,stars_7d,first_seen_at,pushed_at,gh_created_at)
    SELECT 876510+i,'Sort/Repo'||i,ARRAY['rank-check'],100-i,
    CASE WHEN i=2 THEN 100 ELSE i END, 500-i,
    current_date+CASE WHEN i=4 THEN 10 ELSE i END,
    current_date+CASE WHEN i=5 THEN 10 ELSE i END,current_date+i FROM generate_series(1,6)i;
    INSERT INTO repo_star_history(repo_id,day,stars) VALUES
    (876511,current_date-8,12),(876511,current_date,99),
    (876512,current_date-5,100),(876512,current_date,98),
    (876513,current_date-7,80),(876513,current_date-4,112),(876513,current_date,97),
    (876514,current_date-6,90),(876514,current_date,96);`); err != nil {
		t.Fatal(err)
	}
	for i, sortKey := range []string{"", "forks", "growth", "discovered", "pushed", "new"} {
		var ranked wire.Page
		call("GET", "/code?topic=rank-check&sort="+sortKey, "", token, 200, &ranked)
		if len(ranked.Items) == 0 || ranked.Items[0].Title != fmt.Sprintf("Sort/Repo%d", i+1) {
			t.Fatalf("wrong order %s: %+v", sortKey, ranked.Items)
		}
		if sortKey == "growth" && (ranked.Total != 2 || ranked.Items[0].Detail != "17" || ranked.Items[1].Detail != "6") {
			t.Fatal("growth window", ranked)
		}
	}
	for _, path := range []string{"/code?provider=https%3A%2F%2Fgithub.com%2FFixture%2FDemo.git&kind=Windows&sort=discovered", "/sites?provider=alpha.example.org", "/sites?tag=Alpha&prefer=zh"} {
		call("GET", path, "", token, 200, &match)
		if match.Total != 1 {
			t.Fatal(path, match.Total)
		}
	}
	var nav wire.Page
	call("GET", "/facets/code", "", token, 200, &nav)
	topicFound := false
	for _, opt := range nav.Options {
		if opt.Kind == "topic" && opt.Value == "fixture" && opt.Count == 1 {
			topicFound = true
		}
	}
	if !topicFound {
		t.Fatal("missing topic count")
	}
	call("POST", "/library/import", `{"name":"Test novel","q":"https://pan.quark.cn/s/0a1b2c3d4e66","filter":{"category":"novel","tag":"Alpha,Beta"}}`, admin.Token, 200, nil)
	call("GET", "/catalog?category=book&tag=Beta", "", token, 200, &match)
	if match.Total != 1 || match.Items[0].Detail != "novel" {
		t.Fatal("import lost category and tags")
	}
	call("POST", "/library/import", `{"name":"Bad tags","q":"https://pan.quark.cn/s/0a1b2c3d4e67","filter":{"category":"unknown-category"}}`, admin.Token, 400, nil)
	call("GET", "/catalog?origin=desktop-import", "", token, 200, &match)
	if match.Total != 2 {
		t.Fatal("invalid import must roll back")
	}
	// Keep live work visible ahead of newer completed jobs. Neither the
	// private task payload nor the crawled URL should appear in responses.
	call("GET", "/jobs?category=metrics", "", token, 403, nil)
	call("POST", "/jobs/81100/cancel", "{}", token, 403, nil)
	if _, e := f.pool.Exec(t.Context(), `
 INSERT INTO worker_heartbeats(worker_id,role,started_at) VALUES('board','worker',now());
 INSERT INTO jobs(id,kind,state,payload,lease_owner,lease_until,started_at) VALUES
 (81100,'discover','running','{"source_id":"webcrawl","mode":"incremental","extra":"private_board"}','board',now()+interval '5 minutes',now()),
 (81101,'discover','running','{"source_id":"webcrawl"}','gone',now()+interval '5 minutes',now()),
 (81102,'discover','queued','{"source_id":"webcrawl"}','',NULL,NULL);
 INSERT INTO jobs(kind,state,finished_at) SELECT 'retention','succeeded',now() FROM generate_series(1,32);
 INSERT INTO crawl_runs(id,job_id,source_id,mode,status,stats) VALUES(81301,81100,'webcrawl','incremental','running','{"created":4,"unchanged":5}');
 INSERT INTO staged_items(id,source_id,item_key,run_id,payload,state,last_error) VALUES (81401,'webcrawl','private_board',81301,'{}','failed','403 private_board'),(81402,'webcrawl','second',81301,'{}','done','');
 INSERT INTO crawl_frontier(url,host,state,fetched_at,http_status,found_links) VALUES('https://board.example.org/private_board','board.example.org','done',now(),200,4);
 `); e != nil {
		t.Fatal(e)
	}
	readBoard := func(path string) wire.Page {
		t.Helper()
		var v wire.Page
		call("GET", path, "", admin.Token, 200, &v)
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), "private_board") {
			t.Fatal("sensitive field included in " + path)
		}
		return v
	}
	a := readBoard("/activity").Activity
	if a == nil || a.Active < 1 || a.Stuck < 1 || a.Broken < 1 || len(a.Now) == 0 || a.Now[0].Source == "" {
		t.Fatalf("wrong activity %+v", a)
	}
	board := readBoard("/jobs?per_page=2")
	if len(board.Items) != 2 || board.Items[0].State != "running" || board.Items[1].State != "stalled" || board.Items[0].Run == nil || board.Items[0].Run.Duplicates != 5 || board.Items[0].Job.RunID != "81301" {
		t.Fatalf("activity order %+v", board.Items)
	}
	if readBoard("/jobs?category=queue&origin=webcrawl&check=stalled&kind=discover&lane=background&tag=81101").Total != 1 {
		t.Fatal("queue filters")
	}
	if readBoard("/jobs?category=runs&kind=incremental&run_id=81301").Total != 1 {
		t.Fatal("runs")
	}
	if readBoard("/jobs?category=frontier&tag=board.example").Total != 1 {
		t.Fatal("frontier")
	}
	metricsPage := readBoard("/jobs?category=metrics")
	if len(metricsPage.Options) < 20 || len(metricsPage.Hourly) < 47 {
		t.Fatalf("incomplete status %d,%d", len(metricsPage.Options), len(metricsPage.Hourly))
	}
	call("POST", "/jobs/81100/cancel", `{"revision":"0"}`, admin.Token, 409, nil)
	call("POST", "/jobs/81102/cancel", `{"revision":"0"}`, admin.Token, 200, nil)
	call("POST", "/jobs/81102/retry", `{"revision":"0"}`, admin.Token, 409, nil)
	call("POST", "/jobs/81102/retry", `{"revision":"1"}`, admin.Token, 200, nil)
	call("POST", "/jobs/staged/retry", `{"ids":["81401","81402"]}`, admin.Token, 409, nil)
	staged := readBoard("/jobs?category=staged&check=failed&run_id=81301")
	if staged.Total != 1 || staged.Items[0].Description != "403" {
		t.Fatal("rollback or diagnostic failed")
	}
	call("POST", "/jobs/staged/retry", `{"ids":["81401"]}`, admin.Token, 200, nil)
	if readBoard("/jobs?category=staged&check=pending&run_id=81301").Total != 1 {
		t.Fatal("not requeued")
	}

	call("GET", "/sources/webcrawl/settings", "", admin.Token, 200, &cfg)
	if len(cfg.Items[0].Tuning) != 11 {
		t.Fatal("crawler limits missing")
	}
	applyLimits := func(key string, n, code int) {
		t.Helper()
		call("PUT", "/sources/webcrawl/settings", fmt.Sprintf(`{"revision":%q,"interval":120,"enabled":true,"no_render":true,"tuning":[{"key":%q,"value":%d,"max":99999}]}`, cfg.Items[0].Revision, key, n), admin.Token, code, nil)
	}
	applyLimits("seeds", 1, 400)
	applyLimits("run_minutes", 56, 400)
	applyLimits("run_minutes", 13, 200)
	call("GET", "/sources/webcrawl/settings", "", admin.Token, 200, &cfg)
	if cfg.Items[0].Tuning[0].Value != 13 || !cfg.Items[0].NoRender {
		t.Fatal("crawler limits not applied")
	}
	if _, e := f.pool.Exec(t.Context(), `INSERT INTO events(level,kind,message,data) VALUES('warn','lease_reaped','private_board','{"error":"private_board"}')`); e != nil {
		t.Fatal(e)
	}
	if readBoard("/jobs?category=events&check=warn&kind=lease_reaped").Total != 1 || readBoard("/jobs?category=events&kind=staged_retry").Total != 1 {
		t.Fatal("events filtering or audit")
	}
	var prefs wire.Page
	call("GET", "/preferences", "", admin.Token, 200, &prefs)
	if len(prefs.Items) < 17 {
		t.Fatal("preferences missing")
	}
	change := fmt.Sprintf(`{"name":"backup_keep","q":"9","revision":"%s"}`, caps.Revision)
	call("PUT", "/preferences", change, admin.Token, 200, nil)
	call("PUT", "/preferences", change, admin.Token, 409, nil)
	call("PUT", "/preferences", `{"name":"ai_token","q":"test"}`, admin.Token, 400, nil)
	call("GET", "/preferences", "", admin.Token, 200, &prefs)
	for _, item := range prefs.Items {
		if item.ID == "backup_keep" && item.Count != 9 {
			t.Fatal("setting not persisted")
		}
	}
	call("GET", "/capabilities", "", admin.Token, 200, &caps)
	call("PUT", "/preferences", fmt.Sprintf(`{"name":"retain_jobs_days","q":"0","revision":%q}`, caps.Revision), admin.Token, 400, nil)
	call("PUT", "/preferences", fmt.Sprintf(`{"name":"retain_jobs_days","q":"13","revision":%q}`, caps.Revision), admin.Token, 200, nil)
	var refreshed wire.Page
	call("GET", "/preferences", "", admin.Token, 200, &refreshed)
	applied := false
	for _, i := range refreshed.Items {
		if i.ID == "retain_jobs_days" && i.Count == 13 {
			applied = true
		}
	}
	if !applied {
		t.Fatal("preference not reflected by API")
	}
	// The acceptance worker uses its own ten-second settings cache. Force
	// a fresh read to verify persistence without a wall-clock sleep.
	f.rt.Settings.Invalidate()
	if f.rt.Settings.Get(t.Context()).RetainJobsDays != 13 {
		t.Fatal("retention setting was not applied")
	}
	call("POST", "/local-access", `{"name":"start"}`, admin.Token, 403, nil)
	if !caps.Workbench {
		t.Fatal("workbench not advertised")
	}
	work := func(mode, route, auth string, status int, pairs ...string) wire.Page {
		t.Helper()
		fields := []wire.Field{}
		for i := 0; i < len(pairs); i += 2 {
			fields = append(fields, wire.Field{Key: pairs[i], Value: pairs[i+1]})
		}
		b, _ := json.Marshal(wire.Command{Route: route, Locale: "zh-CN", Fields: fields})
		var result wire.Page
		call("POST", "/workspace/"+mode, string(b), auth, status, &result)
		if status == 200 && len(result.Controls) == 0 {
			t.Fatal("missing controls", route)
		}
		return result
	}
	for _, route := range []string{"/admin", "/admin/categories", "/admin/registry", "/admin/resources", "/admin/resources/" + id, "/admin/collect", "/admin/add-site", "/admin/sources", "/admin/sources/netsearch", "/admin/integrations", "/admin/settings", "/admin/sites", "/admin/events", "/admin/jobs", "/admin/backups"} {
		t.Log("workbench", route)
		work("read", route, token, 403)
		work("read", route, admin.Token, 200)
	}
	for _, route := range []string{"/sites", "/code", "/code/rank", "/code/Fixture/Demo", "/r/" + id, "/ai"} {
		t.Log("directory", route)
		work("read", route, token, 200)
	}
	for _, route := range []string{"/admin/login", "/admin/password", "/api/client/v1/devices", "/internal/v1/ingest", "/admin/backups/secret"} {
		work("read", route, admin.Token, 404)
	}
	for _, route := range []string{"//example.org", "/admin/../internal", "/admin%2fsettings", "https://example.org"} {
		work("read", route, admin.Token, 400)
	}
	work("apply", "/admin/categories", token, 403, "action", "add_category", "slug", "desk", "name", "桌面")
	updatedCategories := work("apply", "/admin/categories", admin.Token, 200, "action", "add_category", "slug", "desk", "name", "桌面")
	updatedTree, _ := json.Marshal(updatedCategories.Controls)
	if !strings.Contains(string(updatedTree), "桌面") || !strings.Contains(string(updatedTree), "\"desk\"") {
		t.Fatal("category edit returned a stale tree")
	}
	work("apply", "/admin/categories", admin.Token, 422, "action", "add_rule", "category", "desk", "kind", "keyword", "pattern", "TestWord", "weight", "6")
	work("apply", "/admin/categories", admin.Token, 200, "action", "add_rule", "category", "desk", "kind", "keyword", "pattern", "TestWord", "weight", "0.75")
	var weight float64
	if err := f.pool.QueryRow(t.Context(), "SELECT weight FROM classification_rules WHERE category='desk' AND pattern='TestWord'").Scan(&weight); err != nil || weight != 0.75 {
		t.Fatal("saved rule", err, weight)
	}
	work("apply", "/admin/resources/bulk", admin.Token, 200, "action", "category", "category", "desk", "id", id)
	var slug string
	if err := f.pool.QueryRow(t.Context(), "SELECT category FROM resources WHERE id=$1", id).Scan(&slug); err != nil || slug != "desk" {
		t.Fatal("bulk category", err, slug)
	}
	work("apply", "/admin/settings", admin.Token, 200, "section", "ai", "ai_token", "test-private-token")
	if _, err := f.pool.Exec(t.Context(), `UPDATE sources SET config=config||'{"token":"test-private-token"}'::jsonb WHERE id='netsearch'`); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/admin/settings", "/admin/sources/netsearch", "/admin/collect"} {
		page := work("read", route, admin.Token, 200)
		raw, _ := json.Marshal(page)
		if strings.Contains(string(raw), "test-private-token") {
			t.Fatal("credential exposed", route)
		}
	}
	work("apply", "/admin/sources/netsearch", admin.Token, 400, "config", `{"external_search":true}`)
	// Full management includes downloads. A catalogue-only token can never
	// stream a dump or a diagnostic sample, even if the name is known.
	dir := t.TempDir()
	t.Setenv("LR_BACKUP_DIR", dir)
	const archiveName = "linkradar-20261216T020000Z-manual.dump"
	if e := os.WriteFile(filepath.Join(dir, archiveName), []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	var sample string
	if err := f.pool.QueryRow(t.Context(), `INSERT INTO raw_samples(source_id,url,body) VALUES('netsearch','https://example.org',$1) RETURNING id::text`, []byte("<script>never execute</script>")).Scan(&sample); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/downloads/backup/" + archiveName, "/downloads/sample/" + sample} {
		call("GET", route, "", token, 403, nil)
		call("GET", route, "", admin.Token, 200, nil)
	}
	call("GET", "/downloads/backup/unrelated.txt", "", admin.Token, 404, nil)
	work("apply", "/admin/collect", admin.Token, 200, "section", "engines", "external_search", "on", "custom_search", "https://example.org/search?q={q}")
	call("GET", "/origins", "", admin.Token, 200, &inventory)
	if !inventory.Inventory.External || inventory.Inventory.Available == 0 || inventory.Inventory.DirectorySeeds == 0 {
		t.Fatal("missing configured engine or website seeds", inventory.Inventory)
	}
	work("apply", "/admin/collect", admin.Token, 200, "section", "engines")
	call("GET", "/origins", "", admin.Token, 200, &inventory)
	if inventory.Inventory.External || inventory.Inventory.Available != 0 {
		t.Fatal("disabled search should not be advertised")
	}
	work("apply", "/admin/add-site", token, 403, "url", "notallowed.example.org")
	work("apply", "/admin/add-site", admin.Token, 200, "url", "desk.example.org\nDESK.example.org/\nother.example.org")
	if count(t, f.pool, `SELECT count(*) FROM sources WHERE id='webcrawl' AND config->'seeds' @> '["https://desk.example.org/","https://other.example.org/"]'::jsonb`) != 1 {
		t.Fatal("missing desktop sites")
	}
	work("apply", "/admin/collect", admin.Token, 200, "section", "harvest", "enabled", "on", "topics", "Test fixture", "topic_language", "ja", "topics_per_run", "3")
	work("apply", "/admin/sources/netsearch", admin.Token, 200, "name", "Fixture", "config", `{"topics_per_run":4}`)
	var valid bool
	if err := f.pool.QueryRow(t.Context(), `SELECT config @> '{"token":"test-private-token","topics_per_run":4,"topic_language":"ja"}' FROM sources WHERE id='netsearch'`).Scan(&valid); err != nil || !valid {
		t.Fatal("advanced options clobbered settings", err)
	}
	// Exercise the administrative controllers against persistent state. Redirecting
	// back to a page is insufficient evidence that the requested change succeeded.
	verify := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if err := f.pool.QueryRow(t.Context(), sql, args...).Scan(&ok); err != nil || !ok {
			t.Fatal("unexpected state", sql, err)
		}
	}
	var siteID, linkID, secondID string
	if e := f.pool.QueryRow(t.Context(), `SELECT id::text FROM sites WHERE host='alpha.example.org'`).Scan(&siteID); e != nil {
		t.Fatal(e)
	}
	work("read", "/sites/"+siteID, token, 200)
	sites := work("read", "/admin/sites", admin.Token, 200)
	var categorySelector, categorySave bool
	for _, node := range sites.Controls {
		if node.Role == "select" && node.Name == "category" {
			categorySelector = true
		}
		if node.Role == "submit" && node.Text == "改" {
			categorySave = true
		}
	}
	if !categorySelector || !categorySave {
		t.Fatal("site category controls missing", categorySelector, categorySave)
	}
	work("apply", "/admin/sites", admin.Token, 200, "action", "site", "id", siteID, "status", "hidden")
	verify(`SELECT status='hidden' AND 'status'=ANY(manual_locks) FROM sites WHERE id=$1`, siteID)
	work("apply", "/admin/sites", admin.Token, 200, "action", "site", "id", siteID, "status", "ok")
	work("apply", "/admin/sites", admin.Token, 200, "action", "unlock", "id", siteID)
	verify(`SELECT status='ok' AND cardinality(manual_locks)=0 FROM sites WHERE id=$1`, siteID)
	work("apply", "/admin/resources/"+id, admin.Token, 200, "action", "edit", "title", "Desktop revision", "category", "desk", "tags", "Alpha")
	verify(`SELECT title='Desktop revision' AND 'Alpha'=ANY(tags) AND 'title'=ANY(manual_locks) FROM resources WHERE id=$1`, id)
	work("apply", "/admin/resources/"+id, admin.Token, 200, "action", "unlock")
	verify(`SELECT cardinality(manual_locks)=0 FROM resources WHERE id=$1`, id)
	if err := f.pool.QueryRow(t.Context(), `SELECT id::text FROM resource_links WHERE resource_id=$1 LIMIT 1`, id).Scan(&linkID); err != nil {
		t.Fatal(err)
	}
	work("apply", "/admin/links/"+linkID, admin.Token, 200, "action", "code", "code", "T123")
	work("apply", "/admin/links/"+linkID, admin.Token, 200, "action", "hide")
	verify(`SELECT share_code='T123' AND status='hidden' AND EXISTS(SELECT 1 FROM suppressions WHERE provider=l.provider AND identity=l.identity) FROM resource_links l WHERE id=$1`, linkID)
	work("apply", "/admin/links/"+linkID, admin.Token, 200, "action", "show")
	verify(`SELECT status='active' AND NOT EXISTS(SELECT 1 FROM suppressions WHERE provider=l.provider AND identity=l.identity) FROM resource_links l WHERE id=$1`, linkID)
	call("POST", "/library/import", `{"name":"Second item","q":"https://pan.quark.cn/s/9f8e7d6c5b4a"}`, admin.Token, 200, nil)
	if err := f.pool.QueryRow(t.Context(), `SELECT id::text FROM resources WHERE origin_source='desktop-import' AND id<>$1 LIMIT 1`, id).Scan(&secondID); err != nil {
		t.Fatal(err)
	}
	work("apply", "/admin/resources/"+secondID, admin.Token, 200, "action", "merge", "target", id)
	verify(`SELECT count(*)=2 FROM resource_links WHERE resource_id=$1`, id)
	work("apply", "/admin/resources/"+id+"/split", admin.Token, 200, "title", "New split", "link", linkID)
	verify(`SELECT r.title='New split' AND r.origin_source='split' FROM resource_links l JOIN resources r ON r.id=l.resource_id WHERE l.id=$1`, linkID)
	verify(`SELECT count(*)=1 FROM resource_links WHERE resource_id=$1`, id)
	t.Log("verified website visibility, manual locks, link codes, suppression, merge and split")
	var invite, devices wire.Page
	call("POST", "/devices/pair", "{}", admin.Token, 200, &invite)
	var reader wire.Exchange
	call("POST", "/pair", fmt.Sprintf(`{"request_id":"%s"}`, invite.Items[0].Code), "", 200, &reader)
	call("GET", "/devices", "", reader.Token, 403, nil)
	call("GET", "/devices", "", admin.Token, 200, &devices)
	for _, item := range devices.Items {
		status := 200
		if item.Current {
			status = 409
		}
		call("POST", "/devices/"+item.ID+"/revoke", fmt.Sprintf(`{"revision":"%s"}`, item.Revision), admin.Token, status, nil)
	}
	call("GET", "/catalog", "", reader.Token, 401, nil)
	if _, e := f.pool.Exec(t.Context(), "UPDATE client_devices SET revoked_at=now()"); e != nil {
		t.Fatal(e)
	}
	call("GET", "/catalog", "", token, 401, nil)
}

func TestDesktopSearchParity(t *testing.T) {
	f := setup(t)
	f.unblock()
	code, err := clientapi.Issue(t.Context(), f.pool, false)
	if err != nil {
		t.Fatal(err)
	}
	var auth wire.Exchange
	call := func(method, path, body string, out any) {
		t.Helper()
		req := httptest.NewRequest(method, wire.Prefix+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if auth.Token != "" {
			req.Header.Set("Authorization", "Bearer "+auth.Token)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, req)
		if w.Code/100 != 2 || json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatalf("%s %d %.300s", path, w.Code, w.Body.String())
		}
	}
	call("POST", "/pair", fmt.Sprintf(`{"request_id":%q}`, code), &auth)
	data := make([]netsearch.Hit, 55)
	for i := range data {
		data[i] = hit(fmt.Sprintf("item%03d", i))
		data[i].Title = fmt.Sprintf("GTA6 sample%03d", i)
	}
	f.rt.Engines = []netsearch.Engine{&fakeEngine{id: "X", hits: data[:2]}, &fakeEngine{id: "Y", hits: data[1:]}}
	var task wire.Page
	call("POST", "/searches", `{"request_id":"desktop-55","scope":"online","q":"GTA6","filter":{"prefer":"zh"}}`, &task)
	runPending(t, f.rt, jobs.LaneInteractive)
	ids := map[string]bool{}
	for i, n := range []int{48, 7} {
		var page wire.Page
		call("GET", fmt.Sprintf("/searches/%s/results?presentation=desktop&per_page=48&page=%d", task.ID, i+1), "", &page)
		if page.Total != 55 || len(page.Items) != n {
			t.Fatalf("page %d total=%d items=%d status=%s engines=%+v", i, page.Total, len(page.Items), page.Status, page.Options)
		}
		for _, it := range page.Items {
			ids[it.ID] = true
		}
	}
	if len(ids) != 55 {
		t.Fatal("overlap across pages")
	}
	var overview wire.Page
	call("GET", "/overview?prefer=zh", "", &overview)
	if len(overview.Recent) != 32 || len(overview.Recent[0].Providers) == 0 {
		t.Fatalf("preview missing metadata %d", len(overview.Recent))
	}
	// A mirror burst must not bury other titles on the home screen.
	if _, err := f.pool.Exec(t.Context(), "UPDATE resources SET title='GTA6 mirror' WHERE id IN (SELECT id FROM resources ORDER BY created_at DESC LIMIT 12)"); err != nil {
		t.Fatal(err)
	}
	overview = wire.Page{}
	call("GET", "/overview?prefer=zh", "", &overview)
	titles := map[string]bool{}
	for _, it := range overview.Recent {
		titles[it.Title] = true
	}
	if len(titles) != 32 {
		t.Fatalf("got %d distinct previews", len(titles))
	}
	var summary wire.Page
	call("GET", "/overview?kind=counts", "", &summary)
	if len(summary.Recent) != 0 {
		t.Fatal("unnecessary home query")
	}
}
