package web

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestColdSnapshotIsOptionalAndShared(t *testing.T) {
	s := &Server{}
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	load := func(context.Context) (int, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return 77, nil
	}
	done := make(chan int, 1)
	go func() {
		done <- loadCached(s, "cold", time.Minute, false, load)
	}()
	select {
	case x := <-done:
		if x != 0 {
			t.Fatal(x)
		}
	case <-time.After(time.Second):
		close(release)
		t.Fatal("first page waited on optional dashboard")
	}
	<-started
	if loadCached(s, "cold", time.Minute, false, load) != 0 {
		t.Fatal("unexpected live data")
	}
	close(release)
	if v := cached(s, "cold", time.Minute, load); v != 77 || calls.Load() != 1 {
		t.Fatal(v, calls.Load())
	}
}

func TestExpiredFacetsShareOneBackgroundScanSlot(t *testing.T) {
	s := &Server{}
	for _, key := range []string{"first", "second"} {
		cached(s, key, time.Minute, func(context.Context) (int, error) { return 1, nil })
	}
	start, release, second := make(chan struct{}), make(chan struct{}), make(chan struct{})
	if cached(s, "first", -1, func(context.Context) (int, error) { close(start); <-release; return 2, nil }) != 1 {
		t.Fatal("no stale result")
	}
	<-start
	got := cached(s, "second", -1, func(context.Context) (int, error) { close(second); return 2, nil })
	cold := cached(s, "cold", time.Minute, func(context.Context) (int, error) { return 3, nil })
	select {
	case <-second:
		t.Error("two refreshes ran concurrently")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if got != 1 || cold != 3 {
		t.Fatal(got, cold)
	}
	select {
	case <-second:
	case <-time.After(3 * time.Second):
		t.Fatal("queued scan never started")
	}
}
