package web

import (
	"context"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestIconCacheCoalescesAndCachesMisses(t *testing.T) {
	store := &iconStore{data: map[string]iconData{}, pending: map[string]chan struct{}{}, slots: make(chan struct{}, 2)}
	var calls atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := store.load(context.Background(), "example", func() iconData {
				calls.Add(1)
				return iconData{body: []byte("ok"), until: time.Now().Add(time.Minute)}
			})
			if string(got.body) != "ok" {
				t.Error("lost result")
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 || store.bytes != 2 {
		t.Fatal("duplicate fetches or inconsistent size")
	}
	for i := 0; i < 2; i++ {
		store.load(context.Background(), "miss", func() iconData { calls.Add(1); return iconData{until: time.Now().Add(time.Minute)} })
	}
	if calls.Load() != 2 {
		t.Fatal("negative entry not cached")
	}
}

func TestCatalogControls(t *testing.T) {
	if len(perOptions(24)) != 10 {
		t.Fatal(pageSizes)
	}
	for input, want := range map[string]int{"1": 24, "12": 24, "20": 24, "50": 24, "48": 48, "180": 180, "184": 24, "200": 200, "204": 24, "100": 100, "101": 24, "-2": 24, "many": 24} {
		if got := pageSize(httptest.NewRequest("GET", "/code?per_page="+input, nil), 24); got != want {
			t.Errorf("per_page=%s got %d", input, got)
		}
	}
	c := RepoCard{History: []starSample{{Day: time.Unix(0, 0), Stars: 25}}}
	c.summarize()
	if c.Line != "" || c.Days != 0 {
		t.Fatal("invented history")
	}
	c.History = append(c.History, starSample{Day: time.Unix(86400*3, 0), Stars: 25}, starSample{Day: time.Unix(86400*6, 0), Stars: 20})
	c.summarize()
	if c.Delta != -5 || c.Days != 6 || c.Line != "0.0,3.0 50.0,3.0 100.0,29.0 " {
		t.Errorf("unexpected trace %q Δ%d", c.Line, c.Delta)
	}
}
