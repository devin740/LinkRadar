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
	mu sync.Mutex
	m  map[string]*swrEntry
}

type swrEntry struct {
	v          any
	at         time.Time
	refreshing bool
	ready      chan struct{} // closed once the first value is stored
}

// cached returns the value for key, computing it with f (bounded to 30 s) when missing.
func cached[T any](s *Server, key string, ttl time.Duration, f func(ctx context.Context) (T, error)) T {
	c := &s.cache
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]*swrEntry{}
	}
	e, ok := c.m[key]
	if !ok {
		e = &swrEntry{ready: make(chan struct{}), refreshing: true}
		c.m[key] = e
		c.mu.Unlock()
		v, _ := refreshEntry(c, e, f) // first load: caller waits
		return v
	}
	stale := time.Since(e.at) > ttl
	if stale && !e.refreshing {
		e.refreshing = true
		go func() { _, _ = refreshEntry(c, e, f) }()
	}
	c.mu.Unlock()
	<-e.ready
	c.mu.Lock()
	v, _ := e.v.(T)
	c.mu.Unlock()
	return v
}

func refreshEntry[T any](c *swrCache, e *swrEntry, f func(ctx context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	v, err := f(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	e.refreshing = false
	if err != nil {
		slog.Warn("cached query failed", "err", err)
		if e.at.IsZero() { // never loaded: store the zero value briefly, retry soon
			e.at = time.Now().Add(-time.Hour)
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
			delete(s.cache.m, k) // next request loads fresh data synchronously
		}
	}
}

// ---- cached page data ----

func (s *Server) categoryCounts(ctx context.Context) ([]CategoryCount, error) {
	return cached(s, "cats", 30*time.Second, func(ctx context.Context) ([]CategoryCount, error) { return s.categoryCountsDB(ctx) }), nil
}

type facetSet struct{ g, r, y []Facet }

func (s *Server) facets(ctx context.Context, slugs []string) (genres, regions, years []Facet) {
	f := cached(s, "facets:"+strings.Join(slugs, ","), 2*time.Minute, func(ctx context.Context) (facetSet, error) {
		g, r, y := s.facetsDB(ctx, slugs)
		return facetSet{g, r, y}, nil
	})
	return f.g, f.r, f.y
}

func (s *Server) libraryStats(ctx context.Context) LibraryStats {
	return cached(s, "libstats", 30*time.Second, func(ctx context.Context) (LibraryStats, error) { return s.libraryStatsDB(ctx), nil })
}

func (s *Server) providers(ctx context.Context) []string {
	return cached(s, "providers", 5*time.Minute, func(ctx context.Context) ([]string, error) { return s.providersDB(ctx), nil })
}

func (s *Server) topTags(ctx context.Context, cats []string) []string {
	return cached(s, "toptags:"+strings.Join(cats, ","), 5*time.Minute, func(ctx context.Context) ([]string, error) { return s.topTagsDB(ctx, cats), nil })
}

func (s *Server) hotSearches(ctx context.Context, n int) []string {
	return cached(s, "hot:"+strconv.Itoa(n), time.Minute, func(ctx context.Context) ([]string, error) { return s.hotSearchesDB(ctx, n), nil })
}

func (s *Server) siteTagCounts(ctx context.Context, cat string, n int) []Facet {
	return cached(s, "sitetags:"+strconv.FormatBool(s.st(ctx).HideAdult)+":"+cat+":"+strconv.Itoa(n), 2*time.Minute, func(ctx context.Context) ([]Facet, error) { return s.siteTagCountsDB(ctx, cat, n), nil })
}

func (s *Server) directoryStats(ctx context.Context) DirectoryStats {
	return cached(s, "dirstats", time.Minute, func(ctx context.Context) (DirectoryStats, error) { return s.directoryStatsDB(ctx), nil })
}

// overview is the dashboard data; pages get it instantly (refreshed in the background).
func (s *Server) overview(ctx context.Context, paused bool) (*metrics.Overview, error) {
	o := cached(s, "overview:"+strconv.FormatBool(paused), 10*time.Second, func(ctx context.Context) (*metrics.Overview, error) {
		return s.Metrics.Overview(ctx, paused)
	})
	if o == nil {
		return nil, errors.New("overview unavailable")
	}
	return o, nil
}

func (s *Server) detail(ctx context.Context) *metrics.Detail {
	return cached(s, "detail", 20*time.Second, func(ctx context.Context) (*metrics.Detail, error) { return s.Metrics.Detail(ctx), nil })
}

// warm loads the data every page needs, so the first visitors after a start do not wait.
func (s *Server) warm() {
	ctx := context.Background()
	paused := s.st(ctx).CollectionPaused
	_, _ = s.overview(ctx, paused)
	_, _ = s.categoryCounts(ctx)
	s.libraryStats(ctx)
	s.providers(ctx)
	s.hotSearches(ctx, 12)
	s.directoryStats(ctx)
	s.siteTagCounts(ctx, "", 30)
	s.codeCounts(ctx)
	s.codeLanguages(ctx, "")
	_, _ = s.growthLeaders(ctx)
	s.detail(ctx)
}

// engineCount is the number of enabled online search engines.
func (s *Server) engineCount(ctx context.Context) int {
	return cached(s, "engines", time.Minute, func(ctx context.Context) (int, error) {
		var n int
		err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM sources WHERE kind='search' AND enabled`).Scan(&n)
		return n, err
	})
}

// seedCount is how many seed URLs the web crawler starts from.
func (s *Server) seedCount(ctx context.Context) int {
	return cached(s, "seeds", 5*time.Minute, func(ctx context.Context) (int, error) {
		var raw []byte
		var cfg crawler.Config
		if err := s.Pool.QueryRow(ctx, `SELECT config FROM sources WHERE id='webcrawl'`).Scan(&raw); err == nil {
			_ = json.Unmarshal(raw, &cfg)
		}
		return len(cfg.AllSeeds()), nil
	})
}

func (s *Server) facetGroups(ctx context.Context, section string, slugs []string) []FacetGroup {
	return cached(s, "fg:"+section+":"+strings.Join(slugs, ","), 2*time.Minute, func(ctx context.Context) ([]FacetGroup, error) {
		return s.facetGroupsDB(ctx, section, slugs), nil
	})
}
