package worker

import (
	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/testdb"
	"testing"
	"time"
)

func TestDaily(t *testing.T) {
	db := testdb.New(t)
	for _, sample := range []bool{true, false, false} {
		if err := daily(t.Context(), db, "online", "fixture", "en", "arbitrary term", sample, netsearch.EngineReport{Raw: 6, Pages: 2, New: 1, Error: "timeout"}, 1); err != nil {
			t.Fatal(err)
		}
	}
	var ok bool
	if err := db.QueryRow(t.Context(), `SELECT count(*)=2 AND sum(added) FILTER (where not sample)=2 AND sum(timeouts)=3 AND bool_and(category='all') FROM discovery_daily`).Scan(&ok); err != nil || !ok {
		t.Fatal(err, ok)
	}
}

func TestBackgroundYield(t *testing.T) {
	db := testdb.New(t)
	rt := New(db, &config.Config{AutoPublish: true})
	ctx := t.Context()
	rt.seedHarvestTopics(ctx)
	if _, err := db.Exec(ctx, `INSERT INTO discovery_daily(day,phase,source,lang,category,runs,requests,added)
 VALUES(date_trunc('week',now() AT TIME ZONE 'UTC')::date-1,'collect','archive','en','all',1,2,2)`); err != nil {
		t.Fatal(err)
	}
	out := rt.backgroundEngines(ctx, configuredFixtures(), "en")
	if len(out) != 5 || out[0].ID() != "archive" {
		t.Fatal("yield ordering", out)
	}
}

func TestReleaseCursorAndDuplicate(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	rt := New(db, &config.Config{AutoPublish: true})
	if err := rt.Pipeline.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := (&githubAdapter{rt}).store(ctx, []ghRepo{{ID: 1, FullName: "test/tool", CreatedAt: time.Now(), PushedAt: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	id, hits, err := netsearch.ReleaseAssets("test/tool", []byte(`[{"id":10,"tag_name":"v1","assets":[{"state":"uploaded","id":200,"name":"tool.zip","browser_download_url":"https://github.com/test/tool/releases/download/v1/tool.zip"}]}]`))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := rt.saveRelease(ctx, 1, nil, id, hits); err != nil {
			t.Fatal(err)
		}
	}
	var ok bool
	if err := db.QueryRow(ctx, `SELECT count(*)=1 AND (SELECT release_id=10 FROM release_cursors WHERE repo_id=1) FROM resource_links`).Scan(&ok); err != nil || !ok {
		t.Fatal(err, ok)
	}
}

func TestBackgroundFamiliesAfterRouting(t *testing.T) {
	plan := netsearch.NewPlan("Sample", "ja", "ja", "video", "")
	plan.Sources = []string{"swarm", "torznab", "hashquery"}
	pool := plan.BackgroundPool(configuredFixtures())
	if len(pool) <= 9 {
		t.Fatal("worker inherited interactive cutoff", len(pool))
	}
	for _, e := range pool {
		switch e.ID() {
		case "torznab", "hashindex", "hashcsv", "hashquery", "swarm":
			t.Fatalf("interactive-only engine %s", e.ID())
		}
	}
	got := selectEngines(pool, map[string]float64{"archive": 5, "diskjson": 4, "hashrows": 3}, 0)
	seen := map[string]bool{}
	for _, e := range got {
		seen[e.ID()] = true
	}
	if len(seen) != 5 || !seen["archive"] || !seen["diskjson"] || !seen["hashrows"] {
		t.Fatal(seen)
	}
}

func TestHarvestPreferredShare(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	rt := New(db, &config.Config{})
	_, err := db.Exec(ctx, `INSERT INTO settings(key,value) VALUES('app','{"collection_language":"de"}') ON CONFLICT(key) DO UPDATE SET value=excluded.value`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO harvest_topics(query_key,keyword,origin,lang,pack_version)
    SELECT lang||i,lang||i,'seed',lang,$1 FROM unnest(ARRAY['de','en','fr','zh'])lang,generate_series(1,5)i`, packVersion)
	if err != nil {
		t.Fatal(err)
	}
	got, err := rt.pickHarvestTopics(ctx, 6, nil)
	if err != nil || len(got) != 6 {
		t.Fatal(err, got)
	}
	for i, kw := range got {
		if (kw[:2] == "de") != (i%3 != 2) {
			t.Fatal(got)
		}
	}
}
