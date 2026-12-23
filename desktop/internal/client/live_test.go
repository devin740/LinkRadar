package client

import (
	"context"
	"fmt"
	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/google/uuid"
	"os"
	"testing"
	"time"
)

// Opt in only. Starts an independent fresh instance with automatic collection
// enabled and queries it through the same authenticated IPC as the UI.
func TestLiveCollection(t *testing.T) {
	dir := os.Getenv("LR_LIVE_BUNDLE")
	if dir == "" {
		t.Skip("set LR_LIVE_BUNDLE to opt in to public network requests")
	}
	observe := 20 * time.Second
	if v := os.Getenv("LR_LIVE_OBSERVE"); v != "" {
		duration, err := time.ParseDuration(v)
		if err != nil || duration < observe || duration > 100*time.Second {
			t.Fatal("LR_LIVE_OBSERVE must be between 20s and 100s")
		}
		observe = duration
	}
	tmp := t.TempDir()
	for _, k := range []string{"LOCALAPPDATA", "XDG_DATA_HOME", "HOME"} {
		t.Setenv(k, tmp)
	}
	root, e := platform.Root()
	if e != nil {
		t.Fatal(e)
	}
	p, e := platform.Instance(root, uuid.NewString())
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	key := uuid.NewString()
	previous := os.Getenv("LR_UPGRADE_FROM")
	var before wire.Item
	if previous != "" {
		err := func() error {
			old, s, e := launch(ctx, p, previous, key, true)
			if e != nil {
				return e
			}
			defer old.Close()
			if s.Paused || s.Instance != p.ID {
				return fmt.Errorf("wrong initial instance")
			}
			if _, e = old.Page(ctx, "POST", "/saved/create", wire.Command{Q: "LR-Upgrade"}); e != nil {
				return e
			}
			list, err := old.Page(ctx, "GET", "/saved", nil)
			if err != nil || len(list.Items) != 1 || list.Items[0].Info == "" {
				return fmt.Errorf("old saved search missing: %v", err)
			}
			before = list.Items[0]
			t.Log("stored before upgrade", before.ID, before.Info)
			for {
				queue, e := old.Page(ctx, "GET", "/jobs?check=queued", nil)
				if e != nil {
					return e
				}
				if queue.Total > 5 {
					t.Log("pre-upgrade", s.Version, "queued", queue.Total)
					return nil
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(time.Second):
				}
			}
		}()
		if err != nil {
			t.Fatal(err)
		}
	}
	// Deliberately pass the opposite onboarding preference on reopen.
	c, s, e := launch(ctx, p, dir, key, previous == "")
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	t.Log("version", s.Version, "paused", s.Paused)
	if os.Getenv("LR_LIVE_DNS") == "1" {
		page, err := c.Page(ctx, "POST", "/local-access", wire.Command{Name: "dns-on"})
		if err != nil || len(page.Items) < 2 || !page.Items[1].Enabled {
			t.Fatal("DNS fallback not enabled", err)
		}
	}
	if s.Paused || s.Instance != p.ID {
		t.Fatal("lost collection preference or instance identity")
	}
	if previous != "" {
		saved, e := c.Page(ctx, "GET", "/saved", nil)
		if e != nil || len(saved.Items) != 1 || saved.Items[0].ID != before.ID || saved.Items[0].Info != before.Info || saved.Items[0].Title != before.Title || saved.Items[0].Revision != before.Revision {
			t.Fatal("saved search lost", e)
		}
		t.Log("same instance, saved search and collection preference preserved")
	}
	start := time.Now()
	for {
		var n int
		var counts []int
		var states []string
		for _, route := range []string{"overview", "jobs?check=running", "jobs?check=queued", "sources", "sources?page=2", "catalog", "pending"} {
			list, e := c.Page(ctx, "GET", "/"+route, nil)
			if e != nil {
				t.Fatal(route, e)
			}
			switch route {
			case "overview":
				for _, v := range list.Items {
					counts = append(counts, v.Count)
				}
			case "catalog":
				n = list.Total
			case "pending":
				counts = append(counts, list.Total)
			case "jobs?check=running", "jobs?check=queued":
				counts = append(counts, list.Total)
			default:
				for _, v := range list.Items {
					if v.Info != "search" && v.Enabled && (v.Date != "" || v.Boundary != "" || v.State != "idle") {
						states = append(states, fmt.Sprint(v.ID, "/", v.State, "/", v.Boundary))
					}
				}
			}
		}
		t.Log(time.Since(start).Round(time.Second), "resources,sites,code,apps,running,queue,pending", counts, "catalog", n, states)
		if n > 0 && time.Since(start) >= observe {
			if s.Version == wire.Version {
				page, e := c.Page(ctx, "GET", "/overview", nil)
				if e != nil || len(page.Recent) == 0 {
					t.Fatal("missing recent items", e)
				}
				detail, e := c.Page(ctx, "GET", "/resources/"+page.Recent[0].ID, nil)
				if e != nil || len(detail.Items) == 0 {
					t.Fatal("missing links on most recent resource", e)
				}
				t.Log("recent activity and resource links verified")
				facets, err := c.Page(ctx, "GET", "/facets/catalog", nil)
				if err != nil {
					t.Fatal("catalog filters", err)
				}
				totals := map[string]int{}
				for _, opt := range facets.Options {
					if opt.Kind == "category" && opt.Count > 0 {
						key := opt.Parent
						if key == "" {
							key = opt.Value
						}
						totals[key] += opt.Count
					}
				}
				if len(totals) == 0 {
					t.Fatal("published catalog has no category counts")
				}
				t.Log("published category totals", totals)
			}
			return
		}
		if time.Since(start) > 105*time.Second {
			t.Fatal("no visible resources after automatic collection")
		}
		time.Sleep(5 * time.Second)
	}
}
