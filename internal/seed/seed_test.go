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
	for _, id := range []string{"xcili", "dmhy", "animetosho", "tokyotosho", "academic-rss", "mikan-rss", "melost-map", "dyyjpro-map", "search-lemonto", "search-nyaa", "search-xcili"} {
		if !seen[id].Enabled {
			t.Errorf("missing %s", id)
		}
	}
	t.Logf("seeds %d with international %d", len(crawler.DefaultSeeds), len(crawler.Config{International: true}.AllSeeds()))
}

func TestOptInAndOperatorSwitches(t *testing.T) {
	t.Setenv("LR_BITMAGNET_URL", "http://local.example/graphql")
	pool := testdb.New(t)
	ctx := context.Background()
	if _, err := Sources(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE sources SET enabled=false WHERE id='xcili'"); err != nil {
		t.Fatal(err)
	}
	if n, err := Sources(ctx, pool); n != 0 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	var dht, xcili bool
	if err := pool.QueryRow(ctx, `SELECT (SELECT enabled FROM sources WHERE id='dht'),(SELECT enabled FROM sources WHERE id='xcili')`).Scan(&dht, &xcili); err != nil || !dht || xcili {
		t.Fatalf("%v %v %v", dht, xcili, err)
	}
}
