package seed

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestDiscoveryDefaults(t *testing.T) {
	t.Setenv("LR_BITMAGNET_URL", "")
	seen := map[string]src{}
	for _, s := range defaults() {
		if _, ok := seen[s.ID]; ok || s.ID == "dht" {
			t.Fatalf("duplicate or unconfigured %s", s.ID)
		}
		seen[s.ID] = s
		b, _ := json.Marshal(s.Config)
		source := sources.Source{ID: s.ID, BaseURL: s.BaseURL, Config: b}
		var err error
		switch s.Kind {
		case "site":
			_, err = sources.NewSiteAdapter(source)
		case "sitemap":
			_, err = sources.NewSitemapAdapter(source)
		case "rss":
			_, err = sources.NewRSSAdapter(source)
		}
		if err != nil {
			t.Fatalf("%s: %v", s.ID, err)
		}
	}
	if len(seen) != 4 || !seen["directory"].Enabled || !seen["webcrawl"].Enabled || seen["netsearch"].Enabled || seen["native-dht"].Enabled {
		t.Fatal(seen)
	}
	if seeds := seen["webcrawl"].Config.(map[string]any)["seeds"].([]string); len(seeds) != 0 || len((crawler.Config{}).AllSeeds()) == 0 {
		t.Fatal("default seeds belong in the built-in list, not user configuration")
	}
}

func TestOptInAndOperatorSwitches(t *testing.T) {
	t.Setenv("LR_BITMAGNET_URL", "http://local.example/graphql")
	pool := testdb.New(t)
	ctx := context.Background()
	if _, err := Sources(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE sources SET enabled=false WHERE id='webcrawl'"); err != nil {
		t.Fatal(err)
	}
	if n, err := Sources(ctx, pool); n != 0 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	var dht, webcrawl bool
	if err := pool.QueryRow(ctx, `SELECT (SELECT enabled FROM sources WHERE id='dht'),(SELECT enabled FROM sources WHERE id='webcrawl')`).Scan(&dht, &webcrawl); err != nil || dht || webcrawl {
		t.Fatalf("%v %v %v", dht, webcrawl, err)
	}
}

func TestNativeDHTOptIn(t *testing.T) {
	t.Setenv("LR_NATIVE_DHT", "false")
	t.Setenv("LR_BITMAGNET_URL", "")
	pool := testdb.New(t)
	ctx := context.Background()
	if _, err := Sources(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sources WHERE id IN ('native-dht','dht')`).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	t.Setenv("LR_NATIVE_DHT", "true")
	if n, err := Sources(ctx, pool); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sources SET enabled=false WHERE id='native-dht'`); err != nil {
		t.Fatal(err)
	}
	if n, err := Sources(ctx, pool); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	var enabled bool
	if err := pool.QueryRow(ctx, `SELECT enabled FROM sources WHERE kind='native_dht'`).Scan(&enabled); err != nil || enabled {
		t.Fatal(enabled, err)
	}
}

func TestIndependentDispatchOnUpgrade(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := Sources(ctx, pool); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		var actual string
		if err := pool.QueryRow(ctx, `SELECT coalesce(string_agg(id,',' ORDER BY id),'') FROM enabled_search_sources WHERE coalesce(cooldown_until<=now(),true)`).Scan(&actual); err != nil || actual != want {
			t.Fatalf("%q != %q, %v", actual, want, err)
		}
	}
	check("")
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO sources(id,kind,name,enabled) VALUES('search-custom','search','custom',true)`)
	if _, err := Sources(ctx, pool); err != nil {
		t.Fatal(err)
	}
	check("")
	exec(`UPDATE sources SET config=config||'{"external_search":true}' WHERE id='netsearch'`)
	check("search-custom")
	exec(`UPDATE sources SET cooldown_until=now()+interval '1 hour' WHERE id='search-custom'`)
	check("")
	exec(`UPDATE sources SET enabled=false WHERE id='webcrawl'`)
	check("")
}

func TestDefaultInventory(t *testing.T) {
	t.Setenv("LR_NATIVE_DHT", "false")
	t.Setenv("LR_BITMAGNET_URL", "")
	ctx := context.Background()
	pool := testdb.New(t)
	if _, err := Sources(ctx, pool); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, "SELECT kind, enabled,count(*),string_agg(id,',' ORDER BY id) FROM sources GROUP BY 1,2 ORDER BY 1,2")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind, ids string
		var enabled bool
		var n int
		if err := rows.Scan(&kind, &enabled, &n, &ids); err != nil {
			t.Fatal(err)
		}
		if enabled && (kind == "native_dht" || kind == "bitmagnet") {
			t.Fatal(kind)
		}
		t.Log(kind, enabled, n, ids)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestPublicRepositoriesOnFirstInstall(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := Sources(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var enabled, licensed bool
	const query = `SELECT enabled,config @> '{"licensed_only":true}' FROM sources WHERE id='github'`
	if err := pool.QueryRow(ctx, query).Scan(&enabled, &licensed); err != nil || !enabled || licensed {
		t.Fatal(err, enabled, licensed)
	}
	if _, err := pool.Exec(ctx, `UPDATE sources SET enabled=false WHERE id='github'`); err != nil {
		t.Fatal(err)
	}
	if _, err := Sources(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, query).Scan(&enabled, &licensed); err != nil || enabled || licensed {
		t.Fatal(err, enabled, licensed)
	}
	t.Logf("built-in entry points %d", len(crawler.DefaultSeeds))
}
