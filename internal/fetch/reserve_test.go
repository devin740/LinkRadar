package fetch

import (
	"context"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestRejectedReservationDoesNotMoveSlot(t *testing.T) {
	ctx := context.Background()
	const host = "catalog.example"
	t.Run("memory", func(t *testing.T) {
		f := New(nil, 1024, "test", false)
		if err := f.reserve(ctx, host, time.Minute, time.Second); err != nil {
			t.Fatal(err)
		}
		slot := f.local[host]
		for range 5 {
			if err := f.reserve(ctx, host, time.Minute, time.Second); KindOf(err) != KindThrottled {
				t.Fatal(err)
			}
		}
		if !f.local[host].Equal(slot) {
			t.Fatalf("rejected attempts added %s", f.local[host].Sub(slot))
		}
	})
	t.Run("shared", func(t *testing.T) {
		pool := testdb.New(t)
		f := New(pool, 1024, "test", false)
		get := func() (slot, block time.Time) {
			t.Helper()
			if err := pool.QueryRow(ctx, `SELECT next_at,coalesce(blocked_until,next_at) FROM host_throttle WHERE host=$1`, host).Scan(&slot, &block); err != nil {
				t.Fatal(err)
			}
			return
		}
		if err := f.reserve(ctx, host, time.Minute, time.Second); err != nil {
			t.Fatal(err)
		}
		slot, _ := get()
		for range 5 {
			if err := f.reserve(ctx, host, time.Minute, time.Second); KindOf(err) != KindThrottled {
				t.Fatal(err)
			}
		}
		if next, _ := get(); !next.Equal(slot) {
			t.Errorf("rejected attempts added %s", next.Sub(slot))
		}
		f.blockHost(host, 5*time.Minute, "long")
		_, until := get()
		f.blockHost(host, time.Minute, "short")
		if err := f.reserve(ctx, host, time.Second, time.Second); KindOf(err) != KindRateLimited {
			t.Fatal(err)
		}
		if next, block := get(); !block.Equal(until) || !next.Equal(slot) {
			t.Error("blocked host lost its original deadline or consumed a slot")
		}
	})
}

func TestParallelReservationsOnlyChargeAdmittedRequests(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	f := New(pool, 1024, "test", false)
	results := make(chan error, 12)
	for range cap(results) {
		go func() { results <- f.reserve(ctx, "busy.example", time.Minute, time.Second) }()
	}
	var admitted int
	for range cap(results) {
		if err := <-results; err == nil {
			admitted++
		} else if KindOf(err) != KindThrottled {
			t.Fatal(err)
		}
	}
	var withinOneSlot bool
	err := pool.QueryRow(ctx, `SELECT next_at BETWEEN now() AND now()+interval '1 minute'
			FROM host_throttle WHERE host='busy.example'`).Scan(&withinOneSlot)
	if err != nil || admitted != 1 || !withinOneSlot {
		t.Fatalf("admitted=%d single slot=%v error=%v", admitted, withinOneSlot, err)
	}
}
