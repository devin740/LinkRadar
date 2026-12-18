package web

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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
