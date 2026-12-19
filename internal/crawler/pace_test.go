package crawler

import (
	"context"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestPaceSwitchesDuringRun(t *testing.T) {
	target := 20
	p := newPace(8, func(context.Context) int { return target })
	now := time.Now()
	if cpuCapacity("38000 100000") != .38 {
		t.Fatal("ignored fractional quota")
	}
	for _, tc := range []struct {
		pct, w int
		d      time.Duration
	}{{20, 2, 250 * time.Millisecond}, {50, 5, 100 * time.Millisecond}, {80, 8, 62500 * time.Microsecond}} {
		target = tc.pct
		now = now.Add(6 * time.Second)
		p.sampled = now
		p.refresh(t.Context(), now)
		n, d := p.limits()
		if n != tc.w || d != tc.d {
			t.Fatalf("%d: got %d, %s", target, n, d)
		}
	}
	p.pressure = 2
	if n, d := p.limits(); n != 3 || d != 250*time.Millisecond {
		t.Fatal(n, d)
	}
}

func TestDiscoveredSeedRoundTrip(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	c := Crawler{Pool: db}
	_, err := db.Exec(ctx, `INSERT INTO sites(host,url,status,category,resource_links,discovered_from) VALUES
 ('book.example.org','https://book.example.org/','ok','resource',0,'directory'),
 ('demo.example.net','https://demo.example.net/','ok','music',20,'directory'),
 ('demo.example.com','https://demo.example.com/','ok','music',1,'directory'),
 ('example.edu','https://example.edu/','pending','resource',20,'directory')`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{1, 1, 0} {
		if n, err := c.autoSeeds(ctx, 1); err != nil || n != want {
			t.Fatalf("got %d want %d: %v", n, want, err)
		}
	}
	var n int
	if err = db.QueryRow(ctx, `SELECT count(*) FROM sites s JOIN crawl_frontier f ON s.id=f.site_id
 WHERE discovered_from='directory' AND auto_seed_at IS NOT NULL AND f.priority=104 AND f.state='queued' AND f.is_home`).Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func TestIdleCrawlerStopsDormantSlots(t *testing.T) {
	db := testdb.New(t)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	c := Crawler{Pool: db, Cfg: Config{NoBuiltinSeeds: true, IdleSeconds: 1}, CPUPercent: func(context.Context) int { return 20 }}
	r, err := c.Discover(ctx, &sources.Env{Source: sources.Source{MaxConcurrency: 8}}, "incremental", nil)
	if err != nil || ctx.Err() != nil || r.Stats.WebYield.CPUPercent != 20 {
		t.Fatalf("idle exit: %v %v, %+v", err, ctx.Err(), r.Stats.WebYield)
	}
}
