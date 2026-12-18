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
