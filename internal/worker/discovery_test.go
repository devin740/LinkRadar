package worker

import (
	"context"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestPrivateRepoExcludedAndRestrictedEngineRests(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	rt := &Runtime{Pool: pool}
	a := githubAdapter{rt: rt}
	saved, created, err := a.store(ctx, []ghRepo{{ID: 10, FullName: "example/private", Private: true}, {ID: 11, FullName: "example/open", Topics: []string{"database"}}})
	if err != nil || saved != 1 || created != 1 {
		t.Fatalf("saved %d created %d %v", saved, created, err)
	}
	var name string
	if err := pool.QueryRow(ctx, "SELECT full_name FROM repos").Scan(&name); err != nil || name != "example/open" {
		t.Fatalf("%s %v", name, err)
	}
	e := netsearch.ByID(netsearch.All())["lemonto"]
	_, err = pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,interval_seconds,cooldown_seconds) VALUES($1,'search','fixture',true,900,1800)`, netsearch.SourceID(e.ID()))
	if err != nil {
		t.Fatal(err)
	}
	if len(rt.enabledEngines(ctx)) != 0 {
		t.Fatal("external dispatch without consent")
	}
	if _, err = pool.Exec(ctx, `INSERT INTO sources(id,kind,name,config) VALUES ('netsearch','netsearch','test consent','{"external_search":true}')`); err != nil {
		t.Fatal(err)
	}
	if len(rt.enabledEngines(ctx)) != 1 {
		t.Fatal("engine disabled before test")
	}
	if err := recordEngineRun(ctx, pool, time.Now(), netsearch.EngineReport{Engine: e.ID(), Error: "access_restricted (200)"}, 0, 0, nil, 0); err != nil {
		t.Fatal(err)
	}
	if len(rt.enabledEngines(ctx)) != 0 {
		t.Fatal("challenge did not trigger cooldown")
	}
}

func TestDailyLeaderboardDoesNotResetBackfill(t *testing.T) {
	c := ghCursor{Query: "stars:70..80", Page: 6, Cycle: 3}
	day := time.Date(2026, 11, 21, 1, 0, 0, 0, time.UTC)
	for k := 0; k < 12; k++ {
		q, page := c.dailyQuery(day)
		if q == "" || page != k%10+1 {
			t.Fatalf("daily request %d: %q page %d", k, q, page)
		}
		c.RefreshPage++
	}
	if q, _ := c.dailyQuery(day); q != "" {
		t.Fatal("daily budget reused")
	}
	if _, page := c.dailyQuery(day.Add(24 * time.Hour)); page != 1 || c.Query != "stars:70..80" || c.Page != 6 || c.Cycle != 3 {
		t.Fatalf("cursor changed: %+v", c)
	}
}
