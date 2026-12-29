package web

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestLanguageSnapshotExpiry(t *testing.T) {
	s := &Server{}
	var calls atomic.Int32
	load := func(ctx context.Context) (int32, error) { return calls.Add(1), nil }
	const ttl = time.Minute
	if cachedSnapshot(s, "test", ttl, load) != 1 {
		t.Fatal("initial")
	}
	expire := func() { s.cache.mu.Lock(); s.cache.m["test"].at = time.Now().Add(-2 * ttl); s.cache.mu.Unlock() }
	expire()
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if v := cachedSnapshot(s, "test", ttl, load); v != 2 {
				t.Errorf("old or duplicate generation: %d", v)
			}
		})
	}
	wg.Wait()
	expire()
	if cachedSnapshot(s, "test", ttl, func(ctx context.Context) (int32, error) { return 0, errors.New("offline") }) != 2 {
		t.Fatal("last good snapshot lost")
	}
}

func TestColdLoadRetriesBeforeServingAnotherEmptyOverview(t *testing.T) {
	s := &Server{}
	calls := 0
	load := func(context.Context) (int, error) {
		calls++
		if calls == 1 {
			return 0, context.DeadlineExceeded
		}
		return 15, nil
	}
	if cached(s, "overview", time.Minute, load) != 0 || cached(s, "overview", time.Minute, load) != 15 || calls != 2 {
		t.Fatal("cold failure cached")
	}
}

func TestPageDoesNotBlockOnExpiredLanguageSnapshot(t *testing.T) {
	s := &Server{}
	var calls atomic.Int32
	finish := make(chan struct{})
	started := make(chan struct{})
	load := func(ctx context.Context) (int32, error) {
		n := calls.Add(1)
		if n == 2 {
			close(started)
			select {
			case <-finish:
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		}
		return n, nil
	}
	if pageSnapshot(s, "lang", time.Minute, load) != 1 {
		t.Fatal("missing first generation")
	}
	s.cache.m["lang"].at = time.Now().Add(-time.Hour)
	old := make(chan int32, 1)
	go func() { old <- pageSnapshot(s, "lang", time.Minute, load) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("refresh not started")
	}
	select {
	case v := <-old:
		if v != 1 {
			t.Fatal(v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("page waited for refresh")
	}
	if pageSnapshot(s, "lang", time.Minute, load) != 1 {
		t.Fatal("lost generation during refresh")
	}
	close(finish)
	if cachedSnapshot(s, "lang", time.Minute, load) != 2 || calls.Load() != 2 {
		t.Fatal("inconsistent refreshed generation")
	}
}

func TestLatestRunAfterIdle(t *testing.T) {
	s := &Server{Pool: testdb.New(t)}
	old := time.Now().Add(-time.Hour)
	if got := s.latestRun(&old); got == nil || !got.Equal(old) {
		t.Fatal("fallback lost")
	}
	var finished time.Time
	if err := s.Pool.QueryRow(t.Context(), `INSERT INTO crawl_runs(source_id,mode,status,finished_at) VALUES ('webcrawl','incremental','completed',now()) RETURNING finished_at`).Scan(&finished); err != nil {
		t.Fatal(err)
	}
	s.cache.mu.Lock()
	s.cache.m["last-completed-run"].at = old
	s.cache.mu.Unlock()
	if got := s.latestRun(&old); got == nil || !got.Equal(finished) {
		t.Fatalf("first visit after idle got %v, want %v", got, finished)
	}
	newer := finished.Add(time.Second)
	if got := s.latestRun(&newer); !got.Equal(newer) {
		t.Fatal("completion time moved backwards")
	}
}

func TestColdPageBudget(t *testing.T) {
	s := &Server{}
	gate := make(chan struct{})
	loadCached(s, "detail", time.Minute, false, func(context.Context) (int, error) { <-gate; return 4, nil })
	first, cancel := context.WithCancel(t.Context())
	cancel()
	if !s.coldPending(first, "detail") {
		t.Fatal("cold scan must not block live activity")
	}
	close(gate)
	if s.coldPending(t.Context(), "detail") {
		t.Fatal("stuck after refresh")
	}
}

func TestLiveOverviewDoesNotQueueBehindFacetScan(t *testing.T) {
	s := &Server{}
	key := "overview:false"
	load := func(ctx context.Context) (int, error) { return 1, nil }
	if cached(s, key, time.Minute, load) != 1 {
		t.Fatal("initial snapshot missing")
	}
	s.cache.m[key].at = time.Now().Add(-time.Hour)
	s.cache.staleScan.Lock()
	defer s.cache.staleScan.Unlock()
	done := make(chan struct{})
	cached(s, key, time.Minute, func(context.Context) (int, error) { close(done); return 2, nil })
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked by an unrelated scan")
	}
}
