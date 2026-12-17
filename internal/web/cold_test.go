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
