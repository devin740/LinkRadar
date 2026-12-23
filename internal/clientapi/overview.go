package clientapi

import (
	"context"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/codecat"
)

// Share one in-flight aggregate between sidebar, home and category strips.
// Keep private searches, recent titles and all filtered selections uncached.
type navigationCounts struct {
	total, sites, repos int
	sections            []wire.Facet
	directory           []wire.Facet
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
		if err != nil {
			return
		}
		for _, cat := range codecat.Children("") {
			v.directory = append(v.directory, wire.Facet{Kind: "code", Value: cat.Slug, Label: cat.ZH, Parent: cat.EN})
			if len(v.directory) == 6 {
				break
			}
		}
		rows, err := a.Pool.Query(ctx, `SELECT c.slug,c.name FROM site_categories c
      WHERE c.parent IS NULL AND c.slug<>'resource' AND NOT ($1 AND c.slug='adult')
      AND EXISTS (SELECT FROM sites s JOIN site_categories l ON l.slug=s.category
        WHERE s.status='ok' AND NOT ($1 AND s.category='adult') AND coalesce(l.parent,l.slug)=c.slug)
      ORDER BY c.sort,c.slug LIMIT 6`, hide)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			opt := wire.Facet{Kind: "sites"}
			if err = rows.Scan(&opt.Value, &opt.Label); err != nil {
				return
			}
			v.directory = append(v.directory, opt)
		}
		err = rows.Err()
		return
	})
}

func (a *API) overview(ctx context.Context, hide bool, language string, includeRecent bool) (out wire.Page, err error) {
	v, err := a.navigation(ctx, hide)
	if err != nil {
		return out, err
	}
	// Use the Web home preview, including its bounded grouping and refill.
	if includeRecent {
		recent, e := search.List(ctx, a.Pool, hide, search.Filter{HomePreview: true, Group: true, Sort: "language", Language: language, PerPage: 32, Public: true})
		if e != nil {
			return out, e
		}
		for _, card := range recent.Cards {
			out.Recent = append(out.Recent, resourceItem(card))
		}
	}
	out.Options = v.directory
	apps, _ := a.catalog(ctx)
	out.Items = []wire.Item{{ID: "catalog", Count: v.total}, {ID: "sites", Count: v.sites}, {ID: "code", Count: v.repos}, {ID: "apps", Count: len(apps)}}
	return
}
