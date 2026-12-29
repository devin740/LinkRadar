package clientapi

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/jackc/pgx/v5"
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

func TestDesktopPreviewAndIndependentVisibility(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	a := &API{Pool: db}
	_, err := db.Exec(ctx, `INSERT INTO resources(title,category,origin_source,meta) VALUES
 ('Open course','course','webcrawl','{}'),
 ('Low evidence','movie','native-dht','{}'),
 ('Hidden archive','movie','webcrawl','{}'),
 ('Junk release','software','webcrawl','{}'),
 ('Legacy release','movie','webcrawl','{"upstream_type":"xxx"}'),
 ('Legacy file','movie','webcrawl','{"file_profile":{"representative":"SSNI-123.mp4"}}');
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri)
 SELECT id,'direct',id::text,'example','raw' FROM resources;
 INSERT INTO resource_content_flags VALUES(3,'sensitive'),(4,'spam')`)
	if err != nil {
		t.Fatal(err)
	}
	for _, hide := range []bool{true, false} {
		out, err := a.overview(ctx, hide, "", true)
		if err != nil || len(out.Recent) != 1 || out.Recent[0].Title != "Open course" {
			t.Fatalf("hide=%v recent=%+v err=%v", hide, out.Recent, err)
		}
		for _, id := range []string{"3", "4", "5", "6"} {
			detail, err := a.detail(ctx, id, search.Filter{}, hide)
			if hide || id == "4" {
				if !errors.Is(err, pgx.ErrNoRows) || len(detail.Items) != 0 || detail.Resource != nil {
					t.Fatalf("resource %s bypassed independent visibility: %v %+v", id, err, detail)
				}
			} else if err != nil || detail.Resource == nil || detail.Resource.ID != id {
				t.Fatalf("resource %s not visible when allowed: %v", id, err)
			}
		}
	}
}
