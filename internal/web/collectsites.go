package web

import (
	"context"
	"time"
)

// CollectStats is the 收录来源 summary: configured sources plus collection websites.
type CollectStats struct {
	Total, Sources, ResourceSites, SeedSites, Feeds int
}

func (s *Server) collectStats(ctx context.Context) CollectStats {
	return cached(s, "collectsites", 2*time.Minute, func(ctx context.Context) (CollectStats, error) {
		at := time.Now()
		var st CollectStats
		if err := s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind NOT IN ('directory','peer','federation_push','federation_pull')),
			count(*) FILTER (WHERE kind='rss' AND id LIKE 'feed-%') FROM sources WHERE enabled`).Scan(&st.Sources, &st.Feeds); err != nil {
			return st, err
		}
		var sites int
		if err := s.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE resource_pages > 0),
count(*) FILTER (WHERE (discovered_from='seed' OR (auto_seed_at IS NOT NULL AND status='ok'))) FROM sites WHERE resource_pages>0 OR (discovered_from='seed' OR (auto_seed_at IS NOT NULL AND status='ok')) `).Scan(&sites, &st.ResourceSites, &st.SeedSites); err != nil {
			return st, err
		}
		st.Total = st.Sources + sites
		s.saveDashboard(ctx, "collectsites", at, st)
		return st, nil
	})
}
