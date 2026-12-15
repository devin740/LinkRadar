package web

import (
	"context"
	"time"
)

// CollectSite is a website the collector reads resources from: every crawler seed and every
// site where resource links were found (beside the configured collectors and engines).
type CollectSite struct {
	ID                    int64
	Host, Name, Cat, Icon string
	ResourceLinks, Pages  int
	ResourcePages         int
	LastCrawled           *time.Time
	Seed, Feed            bool
	Status                string
}

// CollectStats is the 收录来源 summary: configured sources plus collection websites.
type CollectStats struct {
	Total, Sources, ResourceSites, SeedSites, Feeds int
	Sites                                           []CollectSite
}

func (s *Server) collectStats(ctx context.Context) CollectStats {
	return cached(s, "collectsites", 2*time.Minute, func(ctx context.Context) (CollectStats, error) {
		var st CollectStats
		_ = s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind NOT IN ('peer','federation_push','federation_pull')),
			count(*) FILTER (WHERE kind='rss' AND id LIKE 'feed-%') FROM sources WHERE enabled`).Scan(&st.Sources, &st.Feeds)
		var sites int
		if err := s.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE resource_pages > 0),
count(*) FILTER (WHERE discovered_from='seed') FROM sites WHERE resource_pages>0 OR discovered_from='seed' `).Scan(&sites, &st.ResourceSites, &st.SeedSites); err != nil {
			return st, err
		}
		rows, err := s.Pool.Query(ctx, `SELECT s.id, s.host, coalesce(nullif(s.title,''), s.host), c.name, c.icon, s.resource_links, s.pages_crawled,
				s.resource_pages, s.last_crawled_at, s.discovered_from = 'seed',
				EXISTS (SELECT 1 FROM sources f WHERE f.id = 'feed-' || regexp_replace(lower(s.host), '[^a-z0-9]+', '-', 'g')), s.status
			FROM sites s JOIN site_categories c ON c.slug = s.category
			WHERE s.resource_pages > 0 OR s.discovered_from = 'seed'
			ORDER BY s.resource_links DESC, s.resource_pages DESC, s.pages_crawled DESC LIMIT 2000`)
		if err != nil {
			return st, err
		}
		defer rows.Close()
		for rows.Next() {
			var c CollectSite
			if rows.Scan(&c.ID, &c.Host, &c.Name, &c.Cat, &c.Icon, &c.ResourceLinks, &c.Pages, &c.ResourcePages, &c.LastCrawled, &c.Seed, &c.Feed, &c.Status) != nil {
				continue
			}
			st.Sites = append(st.Sites, c)
		}
		st.Total = st.Sources + sites
		return st, nil
	})
}
