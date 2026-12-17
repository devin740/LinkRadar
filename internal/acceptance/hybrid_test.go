package acceptance

import (
	"context"
	"encoding/json"
	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/dht"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/sources"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Replace only the origin transport. Production origin fetches never
// permit a loopback address. No keyword may appear on the HTTP request.
type originFixture struct {
	*fakeEngine
	endpoint string
}

func (e originFixture) Home() string { return "" }
func (e originFixture) Search(ctx context.Context, c *netsearch.Client, _ string) ([]netsearch.Hit, error) {
	page, err := c.Do(ctx, "GET", e.endpoint+"/item", nil, nil)
	if err != nil {
		return nil, err
	}
	return originHits(string(page.Body)), nil
}
func originHits(body string) []netsearch.Hit {
	u, _ := url.Parse("https://example.org/item")
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(body))
	var hits []netsearch.Hit
	for _, a := range crawler.ExtractOrigin(u, doc, nil) {
		hits = append(hits, netsearch.Hit{Key: a.ItemKey, Title: a.Title, Content: a.Description, Links: a.Links, PageURL: a.PageURL})
	}
	return hits
}
func TestHybridEvidence(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	if _, err := f.pool.Exec(ctx, `UPDATE sources SET enabled=false,config='{}';
 INSERT INTO sources(id,kind,name,enabled) VALUES('native-dht','native_dht','DHT',true),('webcrawl','webcrawl','web',true),('search-origin','search','origin',true)`); err != nil {
		t.Fatal(err)
	}
	page := func(id string) string {
		title := "PolarAtlas Dataset " + id
		return "<html><title>" + title + "</title><body><h1>" + title + "</h1><a href=\"magnet:?xt=urn:btih:" + strings.Repeat(id, 40) + "\">" + title + "</a></body></html>"
	}
	for _, id := range []string{"a", "c"} {
		a := sources.VerifiedTorrent(dht.Metadata{Hash: strings.Repeat(id, 40), Name: "PolarAtlas Dataset " + id, Size: 1024})
		if _, e := f.rt.Pipeline.Ingest(ctx, a); e != nil {
			t.Fatal(e)
		}
	}
	for _, id := range []string{"b", "c"} {
		hits := originHits(page(id))
		if len(hits) != 1 {
			t.Fatal(hits)
		}
		a := netsearch.Candidates("origin", hits)[0]
		a.SourceID = "webcrawl"
		a.ItemKey = id
		if _, e := f.rt.Pipeline.Ingest(ctx, a); e != nil {
			t.Fatal(e)
		}
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/item" {
			t.Error("unexpected outbound request")
		}
		f.calls.Add(1)
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(page("c")))
	}))
	defer up.Close()
	f.rt.Engines = []netsearch.Engine{originFixture{&fakeEngine{id: "origin"}, up.URL}}
	post := func() string {
		w := f.send("POST", "/api/search/online", "q=PolarAtlas&scope=hybrid&request_id=global-polar-fixture", "a", false)
		var data struct {
			ID string `json:"task_id"`
		}
		if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &data) != nil || data.ID == "" {
			t.Fatal(w.Code, w.Body)
		}
		return data.ID
	}
	id := post()
	check := func(suffix string, total, wantUpgrade int) {
		w := f.send("GET", "/api/search/tasks/"+id+suffix, "", "a", false)
		var data struct {
			Found   int
			Results []struct {
				ID     int64
				Origin string
			}
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Found != total || len(data.Results) != total {
			t.Fatalf("%d %.1200s", w.Code, w.Body)
		}
		ids := map[int64]bool{}
		upgrades := 0
		for _, r := range data.Results {
			ids[r.ID] = true
			if r.Origin == "本轮复核" {
				upgrades++
			}
		}
		if len(ids) != total || upgrades != wantUpgrade {
			var state string
			f.pool.QueryRow(ctx, "select progress::text||status from search_tasks where id=$1", id).Scan(&state)
			t.Fatal(ids, upgrades, f.calls.Load(), state, data.Results)
		}
	}
	check("", 3, 0)
	runPending(t, f.rt, jobs.LaneInteractive)
	check("", 3, 1)
	check("?scope=online", 1, 0)
	if id != post() {
		t.Fatal("duplicate submission")
	}
	if w := f.send("GET", "/search?task="+id, "", "a", true); w.Code != 200 || strings.Count(w.Body.String(), `class="res-card"`) != 3 {
		t.Fatal(w.Code)
	}
	if f.send("GET", "/api/search/tasks/"+id, "", "b", false).Code == 200 {
		t.Fatal("wrong owner")
	}
	runPending(t, f.rt, jobs.LaneInteractive)
	if f.calls.Load() != 1 {
		t.Fatal(f.calls.Load())
	}
}
