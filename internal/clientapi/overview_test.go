package clientapi

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestNavigationCache(t *testing.T) {
	var c countCache
	var scans atomic.Int32
	load := func() (navigationCounts, error) { scans.Add(1); return navigationCounts{total: 17}, nil }
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			v, err := c.get(t.Context(), true, load)
			if err != nil || v.total != 17 {
				t.Error("aggregate", v, err)
			}
		})
	}
	wg.Wait()
	if scans.Load() != 1 {
		t.Fatal("repeated concurrent scans", scans.Load())
	}
	c.get(t.Context(), false, load)
	c.clear()
	c.get(t.Context(), false, load)
	if scans.Load() != 3 {
		t.Fatal("reused totals after visibility change or edit")
	}
	c.clear()
	ready, end := make(chan struct{}), make(chan struct{})
	wg.Go(func() {
		c.get(t.Context(), false, func() (navigationCounts, error) { close(ready); <-end; return navigationCounts{total: 99}, nil })
	})
	<-ready
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.get(ctx, false, load); !errors.Is(err, context.Canceled) {
		t.Error("waiting request did not cancel")
	}
	c.clear()
	close(end)
	wg.Wait()
	if v, _ := c.get(t.Context(), false, load); v.total != 17 {
		t.Error("published invalidated result")
	}
}
