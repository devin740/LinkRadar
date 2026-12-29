package metrics

import (
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestTotalsAndHours(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	now := time.Date(2026, 12, 1, 1, 30, 0, 0, time.UTC)
	_, err := db.Exec(ctx, `INSERT INTO resources(title,created_at,content_updated_at,status)
	SELECT x,$1::timestamptz-x::interval,$1,CASE WHEN x='1 minute' THEN 'hidden' ELSE 'published' END
	FROM unnest(ARRAY['1 minute','2 minutes','1 hour','24 hours','48 hours','31 days']) x`, now)
	if err != nil {
		t.Fatal(err)
	}
	o := &Overview{GeneratedAt: now}
	if err := New(db).resourceTotals(ctx, o); err != nil {
		t.Fatal(err)
	}
	if o.Resources != 5 || o.New24h != 2 || o.NewPrev24h != 1 || o.Updated24h != 3 || o.Hourly[47].Created != 1 || o.Hourly[46].Created != 1 || o.Daily30[29] != 2 || o.Daily30[28] != 1 {
		t.Fatal(o)
	}
}

func TestDashboardDayBoundary(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	at := time.Date(2026, 12, 1, 16, 10, 0, 0, time.UTC)
	_, err := db.Exec(ctx, `INSERT INTO resources(title,created_at,status) SELECT x,$1::timestamptz-x::interval,'published'
 FROM unnest(ARRAY['10 minutes','11 minutes']) x`, at)
	if err != nil {
		t.Fatal(err)
	}
	o := &Overview{GeneratedAt: at}
	if err = New(db).resourceTotals(ctx, o); err != nil {
		t.Fatal(err)
	}
	if o.Daily30[29] != 1 || o.Daily30[28] != 1 || o.New24h != 2 {
		t.Fatalf("UTC+8 midnight split %v", o.Daily30)
	}
}

func TestLinkEvidenceDenominators(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	initial, err := New(pool).compute(ctx, false)
	if err != nil || initial.LinkValidPct != -1 || initial.Assessed != 0 {
		t.Fatal(initial, err)
	}
	_, err = pool.Exec(ctx, `WITH r AS (INSERT INTO resources(title,status) VALUES('Sample','published') RETURNING id)
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state,checked_at)
 SELECT r.id,CASE WHEN i=7 THEN 'magnet' ELSE 'direct' END,i::text,'https://demo.invalid/'||i,'https://demo.invalid/'||i,s,CASE WHEN i<6 THEN now() END
 FROM r, unnest(ARRAY['valid','valid','invalid','needs_code','restricted','unchecked','valid']) WITH ORDINALITY t(s,i)`)
	if err != nil {
		t.Fatal(err)
	}
	o, err := New(pool).compute(ctx, false)
	if err != nil || o.Eligible != 6 || o.Assessed != 4 || o.ValidCount != 2 || o.LinkValidPct != 50 || o.Coverage != 66 || o.LastCheck == nil {
		t.Fatal(o, err)
	}
}

func TestSharedInventory(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	_, err := db.Exec(ctx, `INSERT INTO resources(title,category,status) VALUES ('a','linux','published'),('b','os-image','published'),('c','windows','hidden');
 INSERT INTO repos(id,full_name,is_fork) VALUES (1,'a/b',false),(2,'c/d',true)`)
	if err != nil {
		t.Fatal(err)
	}
	o := &Overview{GeneratedAt: time.Now()}
	if err = New(db).resourceTotals(ctx, o); err != nil {
		t.Fatal(err)
	}
	if o.Resources != 3 || o.Repositories != 1 || o.New24h != 3 || o.Hourly[47].Created != 3 || o.Daily30[29] != 3 || len(o.Categories) != 3 {
		t.Fatal(o)
	}
	for _, n := range o.Categories {
		if n.Count != 1 || (n.Key != "software" && n.Key != "code" && n.Key != "os-image") {
			t.Fatal(n)
		}
	}
}

func TestSourceHealthDoesNotHidePartialFailures(t *testing.T) {
	now := time.Now()
	wait := sourceLevel(SourceHealth{Enabled: true, Status: "idle"})
	partial := sourceLevel(SourceHealth{Enabled: true, Status: "degraded", LastRun: &now, LastSuccess: &now})
	if wait != Idle || partial != Warning {
		t.Fatalf("waiting=%s partial=%s", wait, partial)
	}
	for _, test := range []struct {
		levels         []string
		ok             int
		level, summary string
	}{
		{nil, 0, Idle, "未启用来源"},
		{[]string{Idle}, 0, Idle, "等待首次运行"},
		{[]string{Good, Good, Warning}, 2, Warning, "部分来源降级"},
		{[]string{Serious, Warning, Warning}, 0, Warning, "部分来源降级"},
		{[]string{Serious, Serious, Good}, 1, Serious, "采集异常"},
		{[]string{Good, Good}, 2, Good, "采集运行正常"},
	} {
		o := Overview{WorkersAlive: 1, Sources: []SourceHealth{{Enabled: false, Level: Idle}}}
		for _, lv := range test.levels {
			o.Sources = append(o.Sources, SourceHealth{Enabled: true, Level: lv})
		}
		o.summarizeHealth()
		if o.Level != test.level || o.LevelText != test.summary || o.SourcesOK != test.ok || o.SourcesTotal != len(test.levels) {
			t.Errorf("%v: %d/%d %s %s", test.levels, o.SourcesOK, o.SourcesTotal, o.Level, o.LevelText)
		}
	}
}
