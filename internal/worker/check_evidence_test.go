package worker

import (
	"context"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/linkcheck"
	"github.com/devin740/LinkRadar/internal/metrics"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestProviderIsolation(t *testing.T) {
	b := make([]dueLink, 24)
	r := make([]linkcheck.Result, len(b))
	for i := range b {
		b[i].provider = "ok"
		r[i].State = linkcheck.OK
		if i < 8 {
			b[i].provider = "offline"
			r[i].State = linkcheck.Bad
		}
	}
	s := suspiciousProviders(b, r)
	if !s["offline"] || s["ok"] {
		t.Fatal(s)
	}
}

func TestCheckEvidenceAndMetrics(t *testing.T) {
	ctx := context.Background()
	rt := &Runtime{Pool: testdb.New(t)}
	d := dueLink{url: "https://example.org/a.pdf", provider: "direct"}
	err := rt.Pool.QueryRow(ctx, `WITH item AS (INSERT INTO resources(title) VALUES ('Item') RETURNING id)
		INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri)
		SELECT id,'direct','one',$1,$1 FROM item RETURNING id,check_due_at`, d.url).Scan(&d.id, &d.claim)
	if err != nil {
		t.Fatal(err)
	}
	r := linkcheck.Result{State: linkcheck.OK, Summary: "verified"}
	if ok, err := rt.applyCheck(ctx, d, r, "valid", time.Hour, true); err != nil || !ok {
		t.Fatalf("first update: %v %v", ok, err)
	}
	if ok, err := rt.applyCheck(ctx, d, r, "invalid", time.Hour, true); err != nil || ok {
		t.Fatalf("stale update: %v %v", ok, err)
	}
	if err := rt.Pool.QueryRow(ctx, "SELECT check_due_at FROM resource_links WHERE id=$1", d.id).Scan(&d.claim); err != nil {
		t.Fatal(err)
	}
	if ok, err := rt.applyCheck(ctx, d, r, "invalid", 6*time.Hour, false); err != nil || !ok {
		t.Fatalf("hold: %v %v", ok, err)
	}
	o, err := metrics.New(rt.Pool).Overview(ctx, false)
	if err != nil || o.Checks7d != 1 || o.ChecksValid7d != 1 {
		t.Fatalf("overview: %v %v", o, err)
	}
}
