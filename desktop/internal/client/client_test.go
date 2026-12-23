package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/google/uuid"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRemoteBoundary(t *testing.T) {
	for _, addr := range []string{"http://localhost", "https://admin:pass@example.org", "file:///local", "https://example.org?secret=yes"} {
		if _, e := Remote(addr); e == nil {
			t.Error("accepted", addr)
		}
	}
	c, e := Remote("https://example.org/nas/")
	if e != nil || c.base != "https://example.org/nas/api/client/v1" {
		t.Error(e)
	}
}
func TestAgentRestart(t *testing.T) {
	dir := os.Getenv("LR_TEST_BUNDLE")
	if dir == "" {
		t.Skip("set LR_TEST_BUNDLE for packaged agent")
	}
	tmp := t.TempDir() + "/桌面 数据"
	t.Setenv("LOCALAPPDATA", tmp)
	t.Setenv("XDG_DATA_HOME", tmp)
	t.Setenv("HOME", tmp)
	root, e := platform.Root()
	if e != nil {
		t.Fatal(e)
	}
	p, e := platform.Instance(root, uuid.NewString())
	if e != nil {
		t.Fatal(e)
	}
	key := uuid.NewString()
	var savedID string
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		start := time.Now()
		c, s, e := launch(ctx, p, dir, key, false)
		if e != nil {
			t.Fatal(e)
		}
		func() {
			defer c.Close()
			if s.Instance != p.ID || !s.Paused || !s.Local {
				t.Fatal("unexpected session")
			}
			t.Log("agent ready", i, time.Since(start))
			if i == 0 {
				testBundledSeeds(t, ctx, c, true)
				testLocalReader(t, ctx, c)
			}
			gen := c.generation
			c.generation = "mismatch"
			if _, e := c.Session(ctx); e == nil {
				t.Fatal("accepted stale generation")
			}
			c.generation = gen
			if i == 0 {
				_, e = c.Page(ctx, "POST", "/saved/create", wire.Command{Q: "LR-Fixture"})
				if e != nil {
					t.Fatal(e)
				}
			}
			for _, path := range []string{"/catalog", "/sites", "/code", "/sources", "/jobs", "/saved", "/overview", "/preferences", "/facets/catalog", "/facets/code", "/facets/sites", "/code?sort=forks", "/sources?check=disabled", "/jobs?check=queued"} {
				page, err := c.Page(ctx, "GET", path, nil)
				if err != nil {
					t.Fatal(path, err)
				}
				if path == "/saved" {
					if len(page.Items) != 1 || page.Items[0].Title == "" {
						t.Fatal("subscription missing")
					}
					if i == 0 {
						savedID = page.Items[0].ID
					} else if page.Items[0].ID != savedID {
						t.Fatal("subscription mismatch")
					}
					t.Log("receipt", page.Items[0].ID)
				}
			}
			if i == 1 {
				_, e = c.Page(ctx, "POST", "/backups", wire.Command{})
				if e != nil {
					t.Fatal(e)
				}
				for {
					list, _ := filepath.Glob(filepath.Join(p.Dir, "backups", "*-manual.dump"))
					if len(list) == 1 {
						storage, err := c.Page(ctx, "GET", "/storage", nil)
						if err != nil {
							t.Fatal(err)
						}
						if len(storage.Items) > 1 && storage.Items[1].Enabled {
							result, err := c.Page(ctx, "POST", "/storage/rehearse", wire.Command{Name: filepath.Base(list[0])})
							if err != nil || result.Status != "verified" || len(result.Items) != 7 {
								t.Fatal("rehearsal", result.Status, err)
							}
							t.Log("archive digest and restore verified")
							var dump bytes.Buffer
							orig, readErr := os.ReadFile(list[0])
							if readErr != nil || c.Download(ctx, "backup", filepath.Base(list[0]), &dump) != nil || len(orig) == 0 || !bytes.Equal(orig, dump.Bytes()) {
								t.Fatal("archive mismatch")
							}
							if err = os.WriteFile(list[0], []byte("invalid"), 0600); err != nil {
								t.Fatal(err)
							}
							if _, err = c.Page(ctx, "POST", "/storage/rehearse", wire.Command{Name: filepath.Base(list[0])}); err == nil {
								t.Fatal("accepted changed backup")
							}
							break
						}
					}
					select {
					case <-ctx.Done():
						t.Fatal("backup timeout")
					case <-time.After(time.Second):
					}
				}
			}
		}()
		if _, e = os.Stat(filepath.Join(p.Dir, "data", "postmaster.pid")); !os.IsNotExist(e) {
			t.Fatal("PG did not stop")
		}
	}
}

func testLocalReader(t *testing.T, ctx context.Context, c *Client) {
	t.Helper()
	key := rand.Text() + rand.Text()
	do := func(action string) wire.Page {
		res, err := c.Page(ctx, "POST", "/local-access", wire.Command{Name: action, Through: key})
		if err != nil || strings.Contains(res.Message, key) || len(res.Items) != 2 || res.Items[0].ID != "dht" || res.Items[1].ID != "dns" {
			t.Fatal("local access", action, err)
		}
		return res
	}
	if v := do("status"); v.Status != "stopped" || v.Items[0].Current || v.Items[0].Enabled {
		t.Fatal("unexpected defaults")
	}
	if v := do("status"); v.Items[1].Enabled {
		t.Fatal("DNS fallback must be opt-in")
	}
	if !do("dns-on").Items[1].Enabled || do("dns-off").Items[1].Enabled {
		t.Fatal("DNS choice not applied")
	}
	if v := do("dht-on"); v.Items[0].Current || !v.Items[0].Enabled {
		t.Fatal("DHT must require restart")
	}
	if do("dht-off").Items[0].Enabled {
		t.Fatal("DHT still enabled")
	}
	v := do("start")
	if !strings.HasPrefix(v.Message, "http://127.0.0.1:") {
		t.Fatal("local address")
	}
	httpClient := &http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	check := func(path, token, origin string, code int, contains string) {
		t.Helper()
		method, body := "GET", ""
		if path == "/mcp" {
			method = "POST"
			body = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
		}
		r, err := http.NewRequestWithContext(ctx, method, v.Message+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		res, err := httpClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != code || !bytes.Contains(b, []byte(contains)) || bytes.Contains(b, []byte(key)) {
			t.Fatal("local reader", path, res.StatusCode, err)
		}
	}
	check("/feed.xml", "", "", 401, "")
	check("/feed.xml", key, "https://example.org", 403, "")
	check("/admin", key, "", 404, "")
	check("/api/v1/categories?token=dummy", key, "", 403, "")
	check("/mcp", key, "", 200, "search_resources")
	check("/api/v1/categories", key, "", 200, "")
	check("/feed.xml", key, "", 200, "<rss")
	if do("stop").Status != "stopped" {
		t.Fatal("still running")
	}
	if r, e := httpClient.Get(v.Message + "/feed.xml"); e == nil {
		r.Body.Close()
		t.Fatal("listener left open")
	}
	t.Log("verified local access, RSS, MCP, permissions and DHT default")
}

// TestPausedUpgrade exercises two packaged agents on one disposable profile.
// No live collectors are needed. The legacy seed must not silently become active.
func TestPausedUpgrade(t *testing.T) {
	old, current := os.Getenv("LR_UPGRADE_FROM"), os.Getenv("LR_TEST_BUNDLE")
	if old == "" || current == "" {
		t.Skip("set LR_UPGRADE_FROM and LR_TEST_BUNDLE for a pre-consent upgrade")
	}
	tmp := t.TempDir() + "/Upgrade"
	for _, k := range []string{"LOCALAPPDATA", "XDG_DATA_HOME", "HOME"} {
		t.Setenv(k, tmp)
	}
	root, err := platform.Root()
	if err != nil {
		t.Fatal(err)
	}
	p, err := platform.Instance(root, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	key := uuid.NewString()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	var receipt string
	for i, dir := range []string{old, current, current} {
		func() {
			c, s, err := launch(ctx, p, dir, key, false)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if s.Instance != p.ID || !s.Paused {
				t.Fatal("instance or pause changed")
			}
			t.Log("started", s.Version)
			page := func(method, path string, v any) wire.Page {
				t.Helper()
				out, err := c.Page(ctx, method, path, v)
				if err != nil {
					t.Fatal(path, err)
				}
				return out
			}
			if i == 0 {
				page("POST", "/saved/create", wire.Command{Q: "Upgrade fixture"})
				if oldDHT := page("POST", "/local-access", wire.Command{Name: "dht-on"}); len(oldDHT.Items) == 0 || !oldDHT.Items[0].Enabled {
					t.Fatal("unable to create legacy DHT consent fixture")
				}
				seeds := page("GET", "/sources/webcrawl/settings", nil)
				page("PUT", "/sources/webcrawl/settings", wire.Command{Revision: seeds.Items[0].Revision, Enabled: true, Interval: 120, Q: "https://docs.example.org/"})
				if page("GET", "/origins?category=custom", nil).Total != 1 {
					t.Fatal("legacy seed missing")
				}
			} else {
				testBundledSeeds(t, ctx, c, false)
				access := page("POST", "/local-access", wire.Command{Name: "status"})
				if len(access.Items) == 0 || access.Items[0].ID != "dht" || access.Items[0].Enabled || access.Items[0].Current {
					t.Fatal("legacy DHT consent survived migration")
				}
				inv := page("GET", "/origins", nil).Inventory
				if !s.IndependentSources || s.OnlineSearch || s.HybridDefault || inv == nil || inv.External || inv.Custom != 0 || inv.PriorSeeds != 1 || !inv.Directory || !inv.Crawler || inv.Github {
					t.Fatalf("migration mismatch: %+v", inv)
				}
				editor := page("GET", "/sources/webcrawl/settings", nil)
				if len(editor.Options) != 1 || editor.Options[0].Kind != "prior_seed" || editor.Options[0].Value != "https://docs.example.org/" || len(editor.Items[0].Tags) != 0 {
					t.Fatal("legacy seeds must be reviewable but inactive")
				}
			}
			saved := page("GET", "/saved", nil)
			if len(saved.Items) != 1 || i != 0 && saved.Items[0].ID != receipt {
				t.Fatal("saved search changed")
			}
			receipt = saved.Items[0].ID
		}()
	}
}

// Compare the installed agent's full inventory (including subsequent pages)
// against the publisher list used by the Web build in this checkout.
func testBundledSeeds(t *testing.T, ctx context.Context, c *Client, fresh bool) {
	t.Helper()
	wantSources := 2
	if fresh {
		wantSources++
	}
	seen := 0
	for n := 1; ; n++ {
		page, err := c.Page(ctx, "GET", fmt.Sprintf("/origins?category=inventory&page=%d&per_page=100", n), nil)
		if err != nil {
			t.Fatal(err)
		}
		inv := page.Inventory
		if inv == nil || inv.Builtin != len(crawler.DefaultSeeds) || page.Total != len(crawler.DefaultSeeds) || inv.Custom != 0 || !inv.DefaultSeeds || !inv.Crawler || !inv.Directory || inv.DirectorySeeds != len(crawler.DirectorySeeds) || inv.RSS != 0 || inv.Engines != 0 || inv.External || inv.Github != fresh || inv.Sources != wantSources {
			t.Fatalf("unexpected source inventory: %+v", inv)
		}
		if len(page.Items) == 0 {
			t.Fatal("incomplete publisher inventory")
		}
		for _, item := range page.Items {
			if seen >= len(crawler.DefaultSeeds) || item.URL != crawler.DefaultSeeds[seen] || !item.Enabled {
				t.Fatalf("publisher entry %d differs from Web", seen)
			}
			seen++
		}
		if seen == page.Total {
			t.Logf("Web inventory matched: %d resource URLs, %d directory entries, %d active sources", seen, inv.DirectorySeeds, inv.Sources)
			return
		}
	}
}
