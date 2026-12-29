package clientapi

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
)

// Share one in-flight aggregate between sidebar, home and category strips.
// Keep private searches, recent titles and all filtered selections uncached.
type navigationCounts struct {
	total, sites, repos int
	sections            []wire.Facet
}
type countCache struct {
	mu      sync.Mutex
	value   navigationCounts
	hide    bool
	expires time.Time
	loading chan struct{}
}

func (c *countCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expires = time.Time{}
	c.loading = nil // do not publish a scan started before a successful edit
}
func (c *countCache) get(ctx context.Context, hide bool, load func() (navigationCounts, error)) (navigationCounts, error) {
	for {
		c.mu.Lock()
		if c.hide == hide && time.Now().Before(c.expires) {
			v := c.value
			c.mu.Unlock()
			return v, nil
		}
		if done := c.loading; done != nil {
			c.mu.Unlock()
			select {
			case <-done:
				continue
			case <-ctx.Done():
				return navigationCounts{}, ctx.Err()
			}
		}
		done := make(chan struct{})
		c.loading = done
		c.mu.Unlock()
		v, err := load()
		c.mu.Lock()
		if done == c.loading {
			c.loading = nil
			if err == nil {
				ttl := 15 * time.Second
				if v.total == 0 {
					ttl = 2 * time.Second
				}
				c.value, c.hide, c.expires = v, hide, time.Now().Add(ttl)
			}
		}
		close(done)
		c.mu.Unlock()
		return v, err
	}
}
func (a *API) navigation(ctx context.Context, hide bool) (navigationCounts, error) {
	return a.counts.get(ctx, hide, func() (v navigationCounts, err error) {
		facets, err := a.resourceFacets(ctx, search.Filter{Public: true, SectionsOnly: true}, hide)
		if err != nil {
			return v, err
		}
		v.sections = facets.Options
		for _, s := range v.sections {
			v.total += s.Count
		}
		err = a.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM sites WHERE status='ok' AND NOT ($1 AND category='adult')), (SELECT count(*) FROM repos WHERE NOT is_fork)`, hide).Scan(&v.sites, &v.repos)
		return
	})
}

func (a *API) overview(ctx context.Context, hide bool) (out wire.Page, err error) {
	v, err := a.navigation(ctx, hide)
	if err != nil {
		return out, err
	}
	recent, err := search.List(ctx, a.Pool, hide, search.Filter{HomePreview: true, Public: true, Group: true, Sort: "language", PerPage: 5})
	if err != nil {
		return out, err
	}
	for _, c := range recent.Cards {
		item := wire.Item{ID: strconv.FormatInt(c.ID, 10), Title: c.Title, Info: c.CategoryName, Detail: c.Category, Date: c.FirstSeen.UTC().Format(time.RFC3339)}
		if c.Size > 0 {
			item.Size = strconv.FormatInt(c.Size, 10)
		}
		out.Recent = append(out.Recent, item)
	}
	apps, _ := a.catalog(ctx)
	out.Items = []wire.Item{{ID: "catalog", Count: v.total}, {ID: "sites", Count: v.sites}, {ID: "code", Count: v.repos}, {ID: "apps", Count: len(apps)}}
	return
}
