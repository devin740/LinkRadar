package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestQueueLifecycle(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	id1, c1, err := Enqueue(ctx, pool, Spec{Kind: "discover", DedupeKey: "discover:a", Payload: map[string]string{"s": "a"}})
	if err != nil || !c1 {
		t.Fatal(err)
	}
	id2, c2, _ := Enqueue(ctx, pool, Spec{Kind: "discover", DedupeKey: "discover:a"})
	if c2 || id2 != id1 {
		t.Fatalf("dedupe failed %d %d %v", id1, id2, c2)
	}
	q1 := &Queue{Pool: pool, Owner: "w1", Lease: time.Second}
	j, err := q1.Claim(ctx, LaneBackground)
	if err != nil || j == nil || j.ID != id1 || j.Attempts != 1 {
		t.Fatalf("claim %+v %v", j, err)
	}
	// While running, the dedupe key still blocks duplicates.
	if _, c, _ := Enqueue(ctx, pool, Spec{Kind: "discover", DedupeKey: "discover:a"}); c {
		t.Fatal("duplicate while running")
	}
	// Simulate crash: lease expires, reaper re-queues, another worker claims it.
	time.Sleep(1100 * time.Millisecond)
	if n, _ := Reap(ctx, pool); n != 1 {
		t.Fatalf("reaped %d", n)
	}
	pool.Exec(ctx, `UPDATE jobs SET run_after=now()`)
	q2 := &Queue{Pool: pool, Owner: "w2", Lease: time.Minute}
	j2, _ := q2.Claim(ctx, LaneBackground)
	if j2 == nil || j2.ID != id1 || j2.Attempts != 2 {
		t.Fatalf("reclaim %+v", j2)
	}
	// The crashed worker's late completion must not overwrite the new owner's lease.
	q1.Complete(ctx, id1, "succeeded", nil)
	var state string
	pool.QueryRow(ctx, `SELECT state FROM jobs WHERE id=$1`, id1).Scan(&state)
	if state != "running" {
		t.Fatalf("stale owner completed job: %s", state)
	}
	// Retryable failure -> queued with backoff; exhausting attempts -> dead.
	j2.MaxAttempts = 2
	pool.Exec(ctx, `UPDATE jobs SET max_attempts=2 WHERE id=$1`, id1)
	if err := q2.Fail(ctx, j2, errors.New("boom"), true, 0); err != nil {
		t.Fatal(err)
	}
	pool.QueryRow(ctx, `SELECT state FROM jobs WHERE id=$1`, id1).Scan(&state)
	if state != "dead" {
		t.Fatalf("expected dead, got %s", state)
	}
	if err := Retry(ctx, pool, id1); err != nil {
		t.Fatal(err)
	}
	j3, _ := q2.Claim(ctx, LaneBackground)
	if j3 == nil || j3.Attempts != 1 {
		t.Fatalf("retry claim %+v", j3)
	}
	if err := q2.Complete(ctx, j3.ID, "partial", map[string]int{"n": 1}); err != nil {
		t.Fatal(err)
	}
	pool.QueryRow(ctx, `SELECT state FROM jobs WHERE id=$1`, id1).Scan(&state)
	if state != "partial" {
		t.Fatal(state)
	}
}
