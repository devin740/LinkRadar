package web

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/metrics"
)

// swrCache is a stale-while-revalidate cache for page data that is expensive to compute but
// may be a little old (counts, facets, dashboards). After the first load a request never
// waits for the database: an expired value is served while one background refresh runs.
type swrCache struct {
	// A menu refresh can expire every facet at once. Serialize only stale
	// background scans, leaving cold loads and live requests independent.
	staleScan sync.Mutex
	mu        sync.Mutex
	m         map[string]*swrEntry
}

type swrEntry struct {
	v          any
	at         time.Time
	refreshing bool
	updated    chan struct{} // one shared completion signal per stale refresh
	ready      chan struct{} // closed once the first value is stored
}

// cached returns the value for key, computing it with f (bounded to 30 s) when missing.
func cached[T any](s *Server, key string, ttl time.Duration, f func(ctx context.Context) (T, error)) T {
	return loadCached(s, key, ttl, true, f)
}

// Public chrome can omit optional details while the first snapshot is loading.
// Share the same in-flight refresh with the full dashboard and other callers.
func loadCached[T any](s *Server, key string, ttl time.Duration, wait bool, f func(ctx context.Context) (T, error)) T {
	return cachedValue(s, key, ttl, wait, false, f)
}

// A snapshot is also exposed by the JSON endpoint. Wait for the single
// pending refresh after expiry so the table and API share one generation.
func cachedSnapshot[T any](s *Server, key string, ttl time.Duration, f func(context.Context) (T, error)) T {
	return cachedValue(s, key, ttl, true, true, f)
}

// A page may use the last successful snapshot while the JSON endpoint
// waits for the new one. Both use the same entry, including during refresh.
func pageSnapshot[T any](s *Server, key string, ttl time.Duration, f func(context.Context) (T, error)) T {
	c := &s.cache
	c.mu.Lock()
	e := c.m[key]
	if e != nil {
		if previous, ok := e.v.(T); ok {
			c.mu.Unlock()
			// Trigger a refresh only when expired. Do not wait for the scan.
			cachedValue(s, key, ttl, false, true, f)
			return previous
		}
	}
	c.mu.Unlock()
	return cachedSnapshot(s, key, ttl, f)
}

func cachedValue[T any](s *Server, key string, ttl time.Duration, wait, waitRefresh bool, f func(context.Context) (T, error)) T {
	var zero T
	c := &s.cache
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]*swrEntry{}
	}
	e, ok := c.m[key]
	// A failed cold load has no stale value. Give the next caller a
	// fresh completion channel, and coalesce all waiters on that retry.
	if !ok || (!e.refreshing && (e.at.IsZero() || waitRefresh && time.Since(e.at) > ttl)) {
		replacement := &swrEntry{ready: make(chan struct{}), refreshing: true}
		if ok {
			replacement.v = e.v
		}
		e = replacement
		c.m[key] = e
		c.mu.Unlock()
		if !wait {
			go func() { _, _ = refreshEntry(c, e, key, f) }()
			return zero
		}
		v, _ := refreshEntry(c, e, key, f)
		return v
	}
	stale := time.Since(e.at) > ttl
	if stale && !e.refreshing {
		e.refreshing = true
		e.updated = make(chan struct{})
		go func() {
			// Inventory has its own serialization in metrics.Collector. A slow
			// publisher or facet scan must not delay the live dashboard.
			if !strings.HasPrefix(key, "overview:") {
				c.staleScan.Lock()
				defer c.staleScan.Unlock()
			}
			c.mu.Lock()
			current := c.m[key] == e
			c.mu.Unlock()
			if current {
				_, _ = refreshEntry(c, e, key, f)
			}
		}()
	}
	c.mu.Unlock()
	if wait {
		<-e.ready
	} else {
		select {
		case <-e.ready:
		default:
			return zero
		}
	}
	c.mu.Lock()
	v, _ := e.v.(T)
	c.mu.Unlock()
	return v
}

func refreshEntry[T any](c *swrCache, e *swrEntry, key string, f func(ctx context.Context) (T, error)) (T, error) {
	// A cold overview includes several complete aggregates. Do not keep
	// restarting it halfway through on small hosts. Page reads remain nonblocking.
	budget := 30 * time.Second
	if strings.HasPrefix(key, "overview:") || strings.HasPrefix(key, "seed-counts:") || key == "codecounts" || key == "menu" || key == "menu:filtered" || key == "resource-distribution" || key == "detail" {
		budget = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	v, err := f(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	e.refreshing = false
	if e.updated != nil {
		close(e.updated)
		e.updated = nil
	}
	if err != nil {
		slog.Warn("cached query failed", "cache", strings.SplitN(key, ":", 2)[0], "err", err)
		if e.at.IsZero() {
			select {
			case <-e.ready:
			default:
				close(e.ready)
			}
		}
		old, _ := e.v.(T)
		return old, err
	}
	e.v, e.at = v, time.Now()
	select {
	case <-e.ready:
	default:
		close(e.ready)
	}
	return v, nil
}

// invalidate drops cached keys with the given prefix (after admin edits).
func (s *Server) invalidate(prefix string) {
	s.cache.mu.Lock()
	defer s.cache.mu.Unlock()
	for k := range s.cache.m {
		if strings.HasPrefix(k, prefix) {
			// Keep the last good aggregates visible during a refresh. Each
			// adult-filter and pause state already has its own cache key.
			entry := s.cache.m[k]
			// The built-in list is independent of administrator edits. Keep
			// its in-flight scan shared, even before the first result exists.
			// User rows have separate keys and still invalidate immediately.
			if k == "seed-counts:publishers" && entry.refreshing {
				continue
			}
			if entry.v != nil && (k == "seed-counts:publishers" || k == "menu" || k == "menu:filtered" || strings.HasPrefix(k, "overview:") || k == "cats:" || k == "codecounts" || k == "resource-distribution" || k == "detail" || k == "collectsites") {
				entry.at = time.Unix(1, 0)
				continue
			}
			delete(s.cache.m, k)
		}
	}
}

func (s *Server) invalidateCategoryTree() {
	s.cache.mu.Lock()
	defer s.cache.mu.Unlock()
	for key := range s.cache.m {
		if strings.HasPrefix(key, "cats:") || key == "menu" || key == "menu:filtered" {
			delete(s.cache.m, key)
		}
	}
}

// ---- cached page data ----

func (s *Server) categoryCounts(ctx context.Context) ([]CategoryCount, error) {
	return s.categoryCountsFor(ctx, "")
}
func (s *Server) categoryCountsFor(ctx context.Context, lang string) ([]CategoryCount, error) {
	return s.loadCategoryCounts(lang, true), nil
}

func (s *Server) loadCategoryCounts(lang string, wait bool) []CategoryCount {
	return loadCached(s, "cats:"+lang, 30*time.Second, wait, func(ctx context.Context) ([]CategoryCount, error) { return s.categoryCountsDB(ctx, lang, "true") })
}

func (s *Server) loadPublicCounts(lang string, wait, hide bool) []CategoryCount {
	key := "cats:public:" + strconv.FormatBool(hide) + ":" + lang
	return loadCached(s, key, 30*time.Second, wait, func(ctx context.Context) ([]CategoryCount, error) {
		return s.categoryCountsDB(ctx, lang, publicVisibility(hide))
	})
}

type facetSet struct{ g, r, y []Facet }

func (s *Server) facets(ctx context.Context, slugs []string) (genres, regions, years []Facet) {
	f := cached(s, "facets:"+strings.Join(slugs, ","), 2*time.Minute, func(ctx context.Context) (facetSet, error) {
		g, r, y := s.facetsDB(ctx, slugs)
		return facetSet{g, r, y}, nil
	})
	return f.g, f.r, f.y
}

func (s *Server) providers(ctx context.Context) []string {
	return cached(s, "providers", 5*time.Minute, func(ctx context.Context) ([]string, error) { return s.providersDB(ctx), nil })
}

func (s *Server) topTags(ctx context.Context, cats []string, lang string) []string {
	return cached(s, "toptags:"+strconv.FormatBool(s.st(ctx).HideAdult)+":"+lang+":"+strings.Join(cats, ","), 5*time.Minute, func(ctx context.Context) ([]string, error) { return s.topTagsDB(ctx, cats, lang), nil })
}

func (s *Server) siteTagCounts(ctx context.Context, cat string, n int) []Facet {
	return cached(s, "sitetags:"+strconv.FormatBool(s.st(ctx).HideAdult)+":"+cat+":"+strconv.Itoa(n), 2*time.Minute, func(ctx context.Context) ([]Facet, error) { return s.siteTagCountsDB(ctx, cat, n), nil })
}

func (s *Server) directoryStats(ctx context.Context) DirectoryStats {
	return cached(s, "dirstats", time.Minute, func(ctx context.Context) (DirectoryStats, error) { return s.directoryStatsDB(ctx), nil })
}

// overview is the dashboard data; pages get it instantly (refreshed in the background).
func (s *Server) overview(ctx context.Context, paused bool) (*metrics.Overview, error) {
	o := s.loadOverview(paused, true)
	// A cold request after a long idle period must not present the last
	// visitor's snapshot as current. Reuse the in-flight refresh if possible.
	if o != nil && o.Stale() {
		key := "overview:" + strconv.FormatBool(paused)
		s.cache.mu.Lock()
		var done chan struct{}
		if e := s.cache.m[key]; e != nil {
			done = e.updated
		}
		s.cache.mu.Unlock()
		if done != nil {
			select {
			case <-done:
				o = s.loadOverview(paused, false)
			case <-ctx.Done():
			case <-time.After(3 * time.Second):
			}
		}
	}
	if o == nil {
		return nil, errors.New("overview unavailable")
	}
	return o, nil
}
func (s *Server) loadOverview(paused, wait bool) *metrics.Overview {
	o := loadCached(s, "overview:"+strconv.FormatBool(paused), time.Minute, wait, func(ctx context.Context) (*metrics.Overview, error) {
		o, err := s.Metrics.Overview(ctx, paused)
		if err == nil && o != nil {
			s.saveDashboard(ctx, "overview:"+strconv.FormatBool(paused), o.GeneratedAt, o)
		}
		return o, err
	})
	if o == nil || s.Pool == nil {
		return o
	}
	// A persisted overview can predate a stop or restart. Never wait for a
	// complete library scan to update the worker badge and disk pause state.
	live := cachedSnapshot(s, "live-workers", 5*time.Second, func(ctx context.Context) (*metrics.WorkerStatus, error) {
		ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		defer cancel()
		return metrics.ReadWorkers(ctx, s.Pool)
	})
	if live == nil {
		return o
	}
	return o.WithWorkers(live)
}

// A visitor arriving after an idle spell should see newly ingested data.
// Give a background refresh a short head start, never wait for a full scan.
func (s *Server) homeOverview(ctx context.Context, paused bool) *metrics.Overview {
	old := s.loadOverview(paused, false)
	key := "overview:" + strconv.FormatBool(paused)
	s.cache.mu.Lock()
	entry := s.cache.m[key]
	var done chan struct{}
	if entry != nil && entry.refreshing {
		done = entry.updated
		if done == nil {
			done = entry.ready
		}
	}
	s.cache.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return old
		case <-time.After(140 * time.Millisecond):
			return old
		}
	}
	s.cache.mu.Lock()
	defer s.cache.mu.Unlock()
	if e := s.cache.m[key]; e != nil {
		if o, ok := e.v.(*metrics.Overview); ok {
			return o
		}
	}
	return old
}

func (s *Server) detail(ctx context.Context) *metrics.Detail {
	return s.loadDetail(true)
}

func (s *Server) loadDetail(wait bool) *metrics.Detail {
	return loadCached(s, "detail", 20*time.Second, wait, func(ctx context.Context) (*metrics.Detail, error) {
		d := s.Metrics.Detail(ctx)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if d != nil {
			s.saveDashboard(ctx, "detail", d.GeneratedAt, d)
		}
		return d, nil
	})
}

// Wait only for cold entries, sharing the in-flight query with warm-up and
// other readers. Existing values remain usable during a background refresh.
func (s *Server) coldPending(ctx context.Context, keys ...string) bool {
	for _, key := range keys {
		s.cache.mu.Lock()
		e := s.cache.m[key]
		cold := e != nil && e.v == nil && e.refreshing
		s.cache.mu.Unlock()
		if cold {
			select {
			case <-e.ready:
			case <-ctx.Done():
				return true
			}
		}
	}
	return false
}

// warm loads the data every page needs, so the first visitors after a start do not wait.
func (s *Server) warm() {
	ctx := context.Background()
	st := s.st(ctx)
	_ = s.menu(ctx)
	o, _ := s.overview(ctx, st.CollectionPaused)
	// Avoid caching an empty library during first-time setup and import.
	if st.PublicStatus && o != nil && o.Resources > 0 {
		s.distribution("en", false)
		s.detail(ctx)
		s.applySeedCounts(ctx, &seedPanel{}, nil, firstPublisherHosts(), true)
	}

}

// seedCounts groups the current starting URLs by their best language hint.
func (s *Server) seedCounts() map[string]int {
	return cached(s, "seeds", 5*time.Minute, func(ctx context.Context) (map[string]int, error) {
		var raw []byte
		var cfg crawler.Config
		if err := s.Pool.QueryRow(ctx, `SELECT config FROM sources WHERE id='webcrawl'`).Scan(&raw); err == nil {
			_ = json.Unmarshal(raw, &cfg)
		}
		observed := map[string]string{}
		rows, err := s.Pool.Query(ctx, `SELECT host,lang,CASE WHEN auto_seed_at IS NOT NULL AND status='ok' THEN url ELSE '' END
 FROM sites WHERE (discovered_from='seed' AND lang NOT IN ('','und')) OR (auto_seed_at IS NOT NULL AND status='ok')`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var host, lang, auto string
			if err := rows.Scan(&host, &lang, &auto); err != nil {
				return nil, err
			}
			if auto != "" {
				cfg.Seeds = append(cfg.Seeds, auto)
			}
			if code, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(lang, "_", "-")), "-"); validLanguage(code) && code != "" {
				observed[host] = code
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return cfg.SeedLanguageCounts(observed), nil
	})
}

func (s *Server) facetGroups(ctx context.Context, section string, slugs []string, lang string) []FacetGroup {
	return cached(s, "fg:"+strconv.FormatBool(s.st(ctx).HideAdult)+":"+lang+":"+section+":"+strings.Join(slugs, ","), 2*time.Minute, func(ctx context.Context) ([]FacetGroup, error) {
		return s.facetGroupsDB(ctx, section, slugs, lang), nil
	})
}

// Read the latest completion through crawl_runs_finished_idx independently
// of the expensive overview. Do not move the clock backwards on cache hits.
func (s *Server) latestRun(fallback *time.Time) *time.Time {
	run := cachedSnapshot(s, "last-completed-run", 10*time.Second, func(ctx context.Context) (*time.Time, error) {
		ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		var t *time.Time
		err := s.Pool.QueryRow(ctx, `SELECT max(finished_at) FROM crawl_runs WHERE finished_at IS NOT NULL`).Scan(&t)
		return t, err
	})
	if run != nil && (fallback == nil || run.After(*fallback)) {
		return run
	}
	return fallback
}
